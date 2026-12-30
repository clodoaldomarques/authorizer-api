package ports

import (
	"context"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
)

// HealthChecker é a porta de saída usada pelo readiness para verificar as
// dependências externas do serviço. As implementações concretas ficam em
// internal/adapters/outbound/** e são injetadas em cmd/main.go.
type HealthChecker interface {
	Health(ctx context.Context) error
}

// RequestMetadata carries correlation and tenant headers to integrations and
// to the published event.
type RequestMetadata struct {
	CID    string
	Tenant string
}

// PinAuthenticator validates the PIN block at the authentication service.
type PinAuthenticator interface {
	AuthenticatePIN(ctx context.Context, auth domain.Authorization, meta RequestMetadata) (bool, error)
}

// FraudEvaluator evaluates transaction risk at the antifraud service.
type FraudEvaluator interface {
	EvaluateFraud(ctx context.Context, auth domain.Authorization, meta RequestMetadata) (bool, error)
}

// CardAccountLookup resolves the card PAN to an account UUID at card-api.
type CardAccountLookup interface {
	LookupAccountID(ctx context.Context, pan string, meta RequestMetadata) (string, error)
}

// BalanceBlockRequest carries the data needed to block the transaction amount
// in balances-api, or to reverse a previous block when Reversal is true.
type BalanceBlockRequest struct {
	CorrelationID  string
	ProcessingCode string
	AccountID      string
	OrgID          string
	Amount         string
	Reversal       bool
}

// BalanceBlocker applies the available -> blocked transfer (or its reversal)
// in balances-api.
type BalanceBlocker interface {
	Block(ctx context.Context, req BalanceBlockRequest, meta RequestMetadata) error
}

// Transaction is the write handle used inside an authorization repository
// transaction.
type Transaction interface {
	Insert(ctx context.Context, auth domain.Authorization) error
}

// AuthorizationRepository provides duplicate detection and transactional
// persistence of approved authorizations.
type AuthorizationRepository interface {
	ExistsByDuplicateKey(ctx context.Context, key domain.DuplicateKey) (bool, error)
	RunInTransaction(ctx context.Context, fn func(tx Transaction) error) error
}

// EventPublisher publishes the approved authorization event to SNS.
type EventPublisher interface {
	Publish(ctx context.Context, auth domain.Authorization, meta RequestMetadata) error
}
