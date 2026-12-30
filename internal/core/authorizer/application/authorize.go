package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	"github.com/clodoaldomarques/core-sdk/pkg/otel/tracer"
	"github.com/clodoaldomarques/core-sdk/pkg/zap/logger"
	"github.com/google/uuid"
)

// AuthorizeUseCase orchestrates the transaction authorization flow.
type AuthorizeUseCase struct {
	repo      ports.AuthorizationRepository
	pin       ports.PinAuthenticator
	fraud     ports.FraudEvaluator
	card      ports.CardAccountLookup
	balance   ports.BalanceBlocker
	publisher ports.EventPublisher
	now       func() time.Time
	newAuthID func() (string, error)
	newCorrID func() string
}

var _ ports.AuthorizeUseCase = (*AuthorizeUseCase)(nil)

func NewAuthorizeUseCase(
	repo ports.AuthorizationRepository,
	pin ports.PinAuthenticator,
	fraud ports.FraudEvaluator,
	card ports.CardAccountLookup,
	balance ports.BalanceBlocker,
	publisher ports.EventPublisher,
) *AuthorizeUseCase {
	return &AuthorizeUseCase{
		repo:      repo,
		pin:       pin,
		fraud:     fraud,
		card:      card,
		balance:   balance,
		publisher: publisher,
		now:       func() time.Time { return time.Now() },
		newAuthID: domain.GenerateAuthorizationID,
		newCorrID: func() string { return uuid.NewString() },
	}
}

func (uc *AuthorizeUseCase) Authorize(ctx context.Context, input ports.AuthorizeInput) (ports.AuthorizeResult, error) {
	rootSpan, ctx := tracer.NewSpanFromContext(ctx, "AuthorizeUseCase::Authorize", businessAttributes(input))
	defer rootSpan.End()

	if err := input.Validate(); err != nil {
		rootSpan.SetError(err)
		return ports.AuthorizeResult{}, err
	}

	auth := input.ToAuthorization()
	meta := ports.RequestMetadata{CID: input.XCID, Tenant: input.XTenant}

	refuse := func(code string) (ports.AuthorizeResult, error) {
		result := ports.AuthorizeResult{ResponseCode: code}
		rootSpan.AddAttributes(map[string]any{"response_code": code})
		uc.logProcessed(ctx, input, meta, code)
		return result, nil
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
	exists, err := uc.repo.ExistsByDuplicateKey(stepCtx, auth.DuplicateKey())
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
		return refuse(domain.ResponseCodeDuplicate)
	}

	if auth.IsReversal() {
		if err := contextError(ctx); err != nil {
			return fail(err)
		}
		originalSpan, stepCtx := tracer.NewSpanFromContext(ctx, "AuthorizeUseCase::FindOriginal", businessAttributes(input))
		found, err := uc.repo.ExistsByDuplicateKey(stepCtx, auth.OriginalKey())
		if err != nil {
			originalSpan.SetError(err)
			originalSpan.End()
			if isTimeout(stepCtx, err) {
				return fail(domain.ErrDependencyTimeout)
			}
			return fail(fmt.Errorf("%w: %v", domain.ErrInternal, err))
		}
		originalSpan.AddAttributes(map[string]any{"original_found": found})
		originalSpan.End()
		if !found {
			return refuse(domain.ResponseCodeDenied)
		}
	} else {
		if err := contextError(ctx); err != nil {
			return fail(err)
		}
		pinSpan, stepCtx := tracer.NewSpanFromContext(ctx, "AuthorizeUseCase::AuthenticatePIN", businessAttributes(input))
		approved, err := uc.pin.AuthenticatePIN(stepCtx, auth, meta)
		if err != nil {
			pinSpan.SetError(err)
			pinSpan.End()
			return fail(classifyIntegrationError(stepCtx, err))
		}
		pinSpan.AddAttributes(map[string]any{"approved": approved})
		pinSpan.End()
		if !approved {
			return refuse(domain.ResponseCodeInvalidPIN)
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
			return refuse(domain.ResponseCodeDenied)
		}
	}

	if err := contextError(ctx); err != nil {
		return fail(err)
	}
	cardSpan, stepCtx := tracer.NewSpanFromContext(ctx, "AuthorizeUseCase::LookupCardAccount", businessAttributes(input))
	accountID, err := uc.card.LookupAccountID(stepCtx, auth.PAN, meta)
	if err != nil {
		cardSpan.SetError(err)
		cardSpan.End()
		if isTimeout(stepCtx, err) {
			return fail(domain.ErrDependencyTimeout)
		}
		if errors.Is(err, domain.ErrCardNotFound) {
			return refuse(domain.ResponseCodeDenied)
		}
		return fail(classifyIntegrationError(stepCtx, err))
	}
	cardSpan.End()

	if err := contextError(ctx); err != nil {
		return fail(err)
	}
	balanceSpan, stepCtx := tracer.NewSpanFromContext(ctx, "AuthorizeUseCase::BlockBalance", businessAttributes(input))
	err = uc.balance.Block(stepCtx, ports.BalanceBlockRequest{
		CorrelationID:  uc.newCorrID(),
		ProcessingCode: auth.ProcessingCode,
		AccountID:      accountID,
		OrgID:          meta.Tenant,
		Amount:         auth.AmountBRLString(),
		Reversal:       auth.IsReversal(),
	}, meta)
	if err != nil {
		balanceSpan.SetError(err)
		balanceSpan.End()
		if isTimeout(stepCtx, err) {
			return fail(domain.ErrDependencyTimeout)
		}
		if errors.Is(err, domain.ErrInsufficientBalance) {
			return refuse(domain.ResponseCodeInsufficientBalance)
		}
		return fail(classifyIntegrationError(stepCtx, err))
	}
	balanceSpan.End()

	authorizationID, err := uc.newAuthID()
	if err != nil {
		return fail(fmt.Errorf("%w: %v", domain.ErrInternal, err))
	}
	auth.AuthorizationIDResponse = authorizationID
	auth.ResponseCode = domain.ResponseCodeApproved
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
			return refuse(domain.ResponseCodeDuplicate)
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

	result := ports.AuthorizeResult{
		AuthorizationIDResponse: authorizationID,
		ResponseCode:            domain.ResponseCodeApproved,
	}
	rootSpan.AddAttributes(map[string]any{"response_code": result.ResponseCode})
	uc.logProcessed(ctx, input, meta, result.ResponseCode)
	return result, nil
}

func businessAttributes(input ports.AuthorizeInput) map[string]any {
	return map[string]any{
		"mti":         input.MTI,
		"rrn":         input.RRN,
		"stan":        input.STAN,
		"terminal_id": input.TerminalID,
		"merchant_id": input.MerchantID,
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

func (uc *AuthorizeUseCase) logProcessed(ctx context.Context, input ports.AuthorizeInput, meta ports.RequestMetadata, responseCode string) {
	logger.Info(ctx, "authorization processed", logger.Fields{
		"x_cid":         meta.CID,
		"x_tenant":      meta.Tenant,
		"mti":           input.MTI,
		"rrn":           input.RRN,
		"stan":          input.STAN,
		"response_code": responseCode,
	})
}

func (uc *AuthorizeUseCase) logError(ctx context.Context, input ports.AuthorizeInput, meta ports.RequestMetadata, err error) {
	logger.Error(ctx, "authorization failed", logger.Fields{
		"x_cid":    meta.CID,
		"x_tenant": meta.Tenant,
		"mti":      input.MTI,
		"rrn":      input.RRN,
		"stan":     input.STAN,
		"error":    err.Error(),
	})
}
