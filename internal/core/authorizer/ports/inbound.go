package ports

import (
	"context"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
)

// AuthorizeInput is the validated request data plus the propagation headers.
type AuthorizeInput struct {
	domain.AuthorizationInput
	XCID    string
	XTenant string
}

// AuthorizeResult is the business outcome returned to the HTTP handler.
// ResponseMTI is the derived response MTI for business outcomes (approval and
// refusals); AuthorizationIDResponse is empty for business refusals.
type AuthorizeResult struct {
	ResponseMTI             string
	AuthorizationIDResponse string
	ResponseCode            string
}

// AuthorizeUseCase is the driving port for POST /v1/authorizations.
type AuthorizeUseCase interface {
	Authorize(ctx context.Context, input AuthorizeInput) (AuthorizeResult, error)
}
