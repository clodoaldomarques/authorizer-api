package ports

import "context"

// HealthChecker é a porta de saída usada pelo readiness para verificar as
// dependências externas do serviço. As implementações concretas ficam em
// internal/adapters/outbound/** e são injetadas em cmd/main.go.
type HealthChecker interface {
	Health(ctx context.Context) error
}
