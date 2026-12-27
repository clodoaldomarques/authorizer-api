package cardapi

import (
	"context"
	"net/http"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/adapters/outbound/http/httpx"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	"github.com/google/uuid"
)

const path = "/v1/cards/lookup"

// Client calls card-api to resolve a PAN to an account UUID.
type Client struct {
	http *httpx.Client
}

var _ ports.CardAccountLookup = (*Client)(nil)

func New(baseURL string, timeout time.Duration) *Client {
	return &Client{http: httpx.New(baseURL, timeout)}
}

type lookupRequest struct {
	PAN string `json:"pan"`
}

type lookupResponse struct {
	AccountID string `json:"account_id"`
}

func (c *Client) LookupAccountID(ctx context.Context, pan string, meta ports.RequestMetadata) (string, error) {
	status, raw, err := c.http.PostJSON(ctx, path, meta.CID, meta.Tenant, lookupRequest{PAN: pan})
	if err != nil {
		return "", err
	}
	if status == http.StatusNotFound {
		return "", domain.ErrCardNotFound
	}
	if status != http.StatusOK {
		return "", domain.ErrInvalidDependencyResponse
	}

	var resp lookupResponse
	if err := httpx.DecodeJSON(raw, &resp); err != nil {
		return "", err
	}
	accountID, err := uuid.Parse(resp.AccountID)
	if err != nil || accountID.String() != resp.AccountID {
		return "", domain.ErrInvalidDependencyResponse
	}
	return resp.AccountID, nil
}
