package ports

import (
	"context"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
)

// AuthorizeInput is the Pismo envelope plus the propagation headers.
type AuthorizeInput struct {
	Request domain.PismoRequest
	XCID    string
	XTenant string
}

// AuthorizeResult is the essential business outcome returned to the HTTP
// handler (HTTP 200): approval or a persisted/duplicate refusal.
type AuthorizeResult struct {
	IsApproved         bool
	ResponseCode       string
	MerchantDenialCode string
}

// AuthorizeUseCase is the driving port for POST /v1/authorizations.
type AuthorizeUseCase interface {
	Authorize(ctx context.Context, input AuthorizeInput) (AuthorizeResult, error)
}
