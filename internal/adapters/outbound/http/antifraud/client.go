package antifraud

import (
	"context"
	"net/http"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/adapters/outbound/http/httpx"
	"github.com/clodoaldomarques/authorizer-api/internal/adapters/pismowire"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
)

const path = "/v1/fraud-evaluations"

// Client calls the antifraud service.
type Client struct {
	http *httpx.Client
}

var _ ports.FraudEvaluator = (*Client)(nil)

func New(baseURL string, timeout time.Duration) *Client {
	return &Client{http: httpx.New(baseURL, timeout)}
}

type fraudResponse struct {
	Approved *bool `json:"approved"`
}

func (c *Client) EvaluateFraud(ctx context.Context, auth domain.Authorization, meta ports.RequestMetadata) (bool, error) {
	status, raw, err := c.http.PostJSON(ctx, path, meta.CID, meta.Tenant, pismowire.FromDomain(auth))
	if err != nil {
		return false, err
	}
	if status != http.StatusOK {
		return false, domain.ErrInvalidDependencyResponse
	}

	var resp fraudResponse
	if err := httpx.DecodeJSON(raw, &resp); err != nil {
		return false, err
	}
	if resp.Approved == nil {
		return false, domain.ErrInvalidDependencyResponse
	}
	return *resp.Approved, nil
}
