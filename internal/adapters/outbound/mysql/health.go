package mysql

import (
	"context"
	"database/sql"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
)

// HealthChecker verifies MySQL availability for /health/ready.
type HealthChecker struct {
	db *sql.DB
}

var _ ports.HealthChecker = (*HealthChecker)(nil)

func NewHealthChecker(db *sql.DB) *HealthChecker {
	return &HealthChecker{db: db}
}

func (h *HealthChecker) Health(ctx context.Context) error {
	return h.db.PingContext(ctx)
}
