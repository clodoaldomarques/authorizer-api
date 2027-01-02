package application

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	"github.com/clodoaldomarques/core-sdk/pkg/otel/tracer"
	"github.com/clodoaldomarques/core-sdk/pkg/zap/logger"
	"github.com/google/uuid"
)

// AuthorizeUseCase orchestrates the authorization flow.
type AuthorizeUseCase struct {
	repo          ports.AuthorizationRepository
	authenticator ports.Authenticator
	fraud         ports.FraudEvaluator
	balance       ports.BalanceBlocker
	publisher     ports.EventPublisher
	now           func() time.Time
	newCorrID     func() string
}

var _ ports.AuthorizeUseCase = (*AuthorizeUseCase)(nil)

func NewAuthorizeUseCase(
	repo ports.AuthorizationRepository,
	authenticator ports.Authenticator,
	fraud ports.FraudEvaluator,
	balance ports.BalanceBlocker,
	publisher ports.EventPublisher,
) *AuthorizeUseCase {
	return &AuthorizeUseCase{
		repo:          repo,
		authenticator: authenticator,
		fraud:         fraud,
		balance:       balance,
		publisher:     publisher,
		now:           func() time.Time { return time.Now() },
		newCorrID:     func() string { return uuid.NewString() },
	}
}

func (uc *AuthorizeUseCase) Authorize(ctx context.Context, input ports.AuthorizeInput) (ports.AuthorizeResult, error) {
	ctx, cancel := context.WithTimeout(ctx, domain.TotalAuthorizationTimeout)
	defer cancel()

	rootSpan, ctx := tracer.NewSpanFromContext(ctx, "AuthorizeUseCase::Authorize", businessAttributes(input))
	defer rootSpan.End()

	meta := ports.RequestMetadata{CID: input.XCID, Tenant: input.XTenant}
	auth := input.Authorization

	respond := func(decision domain.Decision) (ports.AuthorizeResult, error) {
		rootSpan.AddAttributes(map[string]any{
			"response_code":        decision.ResponseCode,
			"is_approved":          decision.IsApproved,
			"merchant_denial_code": decision.MerchantDenialCode,
		})
		uc.logProcessed(ctx, input, meta, decision)
		return ports.AuthorizeResult{
			IsApproved:         decision.IsApproved,
			ResponseCode:       decision.ResponseCode,
			MerchantDenialCode: decision.MerchantDenialCode,
		}, nil
	}
	fail := func(err error) (ports.AuthorizeResult, error) {
		rootSpan.SetError(err)
		uc.logError(ctx, input, meta, err)
		return ports.AuthorizeResult{}, err
	}

	if err := contextError(ctx); err != nil {
		return fail(err)
	}

	duplicateSpan, stepCtx := tracer.NewSpanFromContext(ctx, "AuthorizeUseCase::CheckDuplicate", businessAttributes(input))
	exists, err := uc.repo.ExistsByAuthorizationID(stepCtx, auth.ID)
	if err != nil {
		duplicateSpan.SetError(err)
		duplicateSpan.End()
		if isTimeout(stepCtx, err) {
			return fail(domain.ErrDependencyTimeout)
		}
		return fail(fmt.Errorf("%w: %v", domain.ErrInternal, err))
	}
	duplicateSpan.AddAttributes(map[string]any{"duplicate": exists})
	duplicateSpan.End()
	if exists {
		return respond(domain.DuplicateDecision())
	}

	if err := contextError(ctx); err != nil {
		return fail(err)
	}
	authSpan, stepCtx := tracer.NewSpanFromContext(ctx, "AuthorizeUseCase::Authenticate", businessAttributes(input))
	approved, err := uc.authenticator.Authenticate(stepCtx, auth, meta)
	if err != nil {
		authSpan.SetError(err)
		authSpan.End()
		return fail(classifyIntegrationError(stepCtx, err))
	}
	authSpan.AddAttributes(map[string]any{"approved": approved})
	authSpan.End()
	if !approved {
		decision := domain.AuthenticationDeniedDecision()
		if err := uc.persistDecision(ctx, auth, decision); err != nil {
			if errors.Is(err, domain.ErrDuplicate) {
				return respond(domain.DuplicateDecision())
			}
			return fail(classifyPersistenceError(ctx, err))
		}
		return respond(decision)
	}

	if err := contextError(ctx); err != nil {
		return fail(err)
	}
	fraudSpan, stepCtx := tracer.NewSpanFromContext(ctx, "AuthorizeUseCase::EvaluateFraud", businessAttributes(input))
	approved, err = uc.fraud.EvaluateFraud(stepCtx, auth, meta)
	if err != nil {
		fraudSpan.SetError(err)
		fraudSpan.End()
		return fail(classifyIntegrationError(stepCtx, err))
	}
	fraudSpan.AddAttributes(map[string]any{"approved": approved})
	fraudSpan.End()
	if !approved {
		decision := domain.FraudDeniedDecision()
		if err := uc.persistDecision(ctx, auth, decision); err != nil {
			if errors.Is(err, domain.ErrDuplicate) {
				return respond(domain.DuplicateDecision())
			}
			return fail(classifyPersistenceError(ctx, err))
		}
		return respond(decision)
	}

	if err := contextError(ctx); err != nil {
		return fail(err)
	}
	balanceSpan, stepCtx := tracer.NewSpanFromContext(ctx, "AuthorizeUseCase::BlockBalance", businessAttributes(input))
	err = uc.balance.Block(stepCtx, ports.BalanceBlockRequest{
		CorrelationID:  uc.newCorrID(),
		ProcessingCode: auth.ProcessingCode,
		AccountID:      accountIDString(auth),
		OrgID:          meta.Tenant,
		Amount:         amountSettlementFixed(auth),
	}, meta)
	if err != nil {
		balanceSpan.SetError(err)
		balanceSpan.End()
		if isTimeout(stepCtx, err) {
			return fail(domain.ErrDependencyTimeout)
		}
		if errors.Is(err, domain.ErrInsufficientBalance) {
			decision := domain.InsufficientBalanceDecision()
			if err := uc.persistDecision(ctx, auth, decision); err != nil {
				if errors.Is(err, domain.ErrDuplicate) {
					return respond(domain.DuplicateDecision())
				}
				return fail(classifyPersistenceError(ctx, err))
			}
			return respond(decision)
		}
		return fail(classifyIntegrationError(stepCtx, err))
	}
	balanceSpan.End()

	decision := domain.ApprovedDecision()
	auth.Decision = decision
	auth.CreatedAt = uc.now().UTC()

	if err := contextError(ctx); err != nil {
		return fail(err)
	}
	persistSpan, txCtx := tracer.NewSpanFromContext(ctx, "AuthorizeUseCase::Persist", businessAttributes(input))
	var insertErr, publishErr error
	txErr := uc.repo.RunInTransaction(txCtx, func(tx ports.Transaction) error {
		if err := contextError(txCtx); err != nil {
			return err
		}
		insertSpan, insertCtx := tracer.NewSpanFromContext(txCtx, "AuthorizeUseCase::InsertAuthorization", businessAttributes(input))
		if err := tx.Insert(insertCtx, auth); err != nil {
			insertSpan.SetError(err)
			insertSpan.End()
			insertErr = err
			return err
		}
		insertSpan.End()
		if err := contextError(txCtx); err != nil {
			return err
		}
		publishSpan, publishCtx := tracer.NewSpanFromContext(txCtx, "AuthorizeUseCase::PublishEvent", businessAttributes(input))
		if err := uc.publisher.Publish(publishCtx, auth, meta); err != nil {
			publishSpan.SetError(err)
			publishSpan.End()
			publishErr = err
			return err
		}
		publishSpan.End()
		return nil
	})
	if txErr != nil {
		if errors.Is(txErr, domain.ErrDuplicate) || errors.Is(insertErr, domain.ErrDuplicate) {
			persistSpan.AddAttributes(map[string]any{"duplicate": true})
			persistSpan.End()
			return respond(domain.DuplicateDecision())
		}
		persistSpan.SetError(txErr)
		persistSpan.End()
		if isTimeout(txCtx, txErr) || isTimeout(txCtx, publishErr) || errors.Is(insertErr, domain.ErrDependencyTimeout) {
			return fail(domain.ErrDependencyTimeout)
		}
		if publishErr != nil {
			return fail(domain.ErrDependencyUnavailable)
		}
		return fail(fmt.Errorf("%w: %v", domain.ErrInternal, txErr))
	}
	persistSpan.End()

	return respond(decision)
}

func (uc *AuthorizeUseCase) persistDecision(ctx context.Context, base domain.Authorization, decision domain.Decision) error {
	auth := base
	auth.Decision = decision
	auth.CreatedAt = uc.now().UTC()
	return uc.repo.RunInTransaction(ctx, func(tx ports.Transaction) error {
		if err := contextError(ctx); err != nil {
			return err
		}
		return tx.Insert(ctx, auth)
	})
}

func accountIDString(auth domain.Authorization) string {
	if auth.AccountID == nil {
		return ""
	}
	return strconv.FormatInt(*auth.AccountID, 10)
}

func amountSettlementFixed(auth domain.Authorization) string {
	if auth.AmountSettlement == nil {
		return ""
	}
	return auth.AmountSettlement.StringFixed(2)
}

func classifyPersistenceError(ctx context.Context, err error) error {
	if isTimeout(ctx, err) {
		return domain.ErrDependencyTimeout
	}
	if errors.Is(err, domain.ErrInternal) {
		return domain.ErrInternal
	}
	return fmt.Errorf("%w: %v", domain.ErrInternal, err)
}

func businessAttributes(input ports.AuthorizeInput) map[string]any {
	return map[string]any{
		"authorization_id": input.Authorization.ID,
		"x_cid":            input.XCID,
		"x_tenant":         input.XTenant,
	}
}

func contextError(ctx context.Context) error {
	if ctx.Err() != nil {
		return domain.ErrDependencyTimeout
	}
	return nil
}

func isTimeout(ctx context.Context, err error) bool {
	if errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, domain.ErrDependencyTimeout) {
		return true
	}
	if ctx != nil && ctx.Err() != nil {
		return true
	}
	return false
}

func classifyIntegrationError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if isTimeout(ctx, err) {
		return domain.ErrDependencyTimeout
	}
	switch {
	case errors.Is(err, domain.ErrDependencyUnavailable):
		return domain.ErrDependencyUnavailable
	case errors.Is(err, domain.ErrInvalidDependencyResponse):
		return domain.ErrInvalidDependencyResponse
	case errors.Is(err, domain.ErrInternal):
		return domain.ErrInternal
	default:
		return domain.ErrInternal
	}
}

func (uc *AuthorizeUseCase) logProcessed(ctx context.Context, input ports.AuthorizeInput, meta ports.RequestMetadata, decision domain.Decision) {
	logger.Info(ctx, "authorization processed", logger.Fields{
		"x_cid":            meta.CID,
		"x_tenant":         meta.Tenant,
		"authorization_id": input.Authorization.ID,
		"response_code":    decision.ResponseCode,
		"is_approved":      decision.IsApproved,
	})
}

func (uc *AuthorizeUseCase) logError(ctx context.Context, input ports.AuthorizeInput, meta ports.RequestMetadata, err error) {
	logger.Error(ctx, "authorization failed", logger.Fields{
		"x_cid":            meta.CID,
		"x_tenant":         meta.Tenant,
		"authorization_id": input.Authorization.ID,
		"error":            err.Error(),
	})
}
