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

// Authenticator performs cardholder authentication. The concrete adapter is
// injected in cmd/main.go.
type Authenticator interface {
	Authenticate(ctx context.Context, auth domain.Authorization, meta RequestMetadata) (bool, error)
}

// FraudEvaluator evaluates authorization risk at the antifraud service. The
// adapter is responsible for mapping the canonical authorization to the
// antifraud wire contract.
type FraudEvaluator interface {
	EvaluateFraud(ctx context.Context, auth domain.Authorization, meta RequestMetadata) (bool, error)
}

// BalanceBlockRequest carries the data needed to block the transaction amount
// in balances-api.
type BalanceBlockRequest struct {
	CorrelationID  string
	ProcessingCode string
	AccountID      string
	OrgID          string
	Amount         string
}

// BalanceBlocker applies the available -> blocked transfer in balances-api.
type BalanceBlocker interface {
	Block(ctx context.Context, req BalanceBlockRequest, meta RequestMetadata) error
}

// Transaction is the write handle used inside an authorization repository
// transaction.
type Transaction interface {
	Insert(ctx context.Context, auth domain.Authorization) error
}

// AuthorizationRepository provides duplicate detection and transactional
// persistence of authorization decisions.
type AuthorizationRepository interface {
	ExistsByAuthorizationID(ctx context.Context, authorizationID string) (bool, error)
	RunInTransaction(ctx context.Context, fn func(tx Transaction) error) error
}

// EventPublisher publishes the approved authorization event to SNS.
type EventPublisher interface {
	Publish(ctx context.Context, auth domain.Authorization, meta RequestMetadata) error
}
