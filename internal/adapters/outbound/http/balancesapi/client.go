package balancesapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/adapters/outbound/http/httpx"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
)

const path = "/v1/balances/accounts/entries"

// Client applies account balance entries at balances-api.
type Client struct {
	http *httpx.Client
}

var _ ports.BalanceBlocker = (*Client)(nil)

func New(baseURL string, timeout time.Duration) *Client {
	return &Client{http: httpx.New(baseURL, timeout)}
}

type impact struct {
	Balance   string   `json:"balance"`
	Operation string   `json:"operation"`
	Amount    string   `json:"amount"`
	Rules     []string `json:"rules"`
}

type entryRequest struct {
	CorrelationID  string   `json:"correlation_id"`
	ProcessingCode string   `json:"processing_code"`
	AccountID      string   `json:"account_id"`
	OrgID          string   `json:"org_id"`
	Impacts        []impact `json:"impacts"`
}

type errorResponse struct {
	Code  string `json:"code"`
	Error string `json:"error"`
}

func (c *Client) Block(ctx context.Context, req ports.BalanceBlockRequest, meta ports.RequestMetadata) error {
	impacts := []impact{
		{
			Balance:   "available",
			Operation: "DEBIT",
			Amount:    req.Amount,
			Rules:     []string{"consider_available_balance"},
		},
		{
			Balance:   "blocked",
			Operation: "CREDIT",
			Amount:    req.Amount,
			Rules:     []string{},
		},
	}
	if req.Reversal {
		impacts = []impact{
			{
				Balance:   "available",
				Operation: "CREDIT",
				Amount:    req.Amount,
				Rules:     []string{},
			},
			{
				Balance:   "blocked",
				Operation: "DEBIT",
				Amount:    req.Amount,
				Rules:     []string{"consider_blocked_balance"},
			},
		}
	}
	status, raw, err := c.http.PostJSON(ctx, path, meta.CID, meta.Tenant, entryRequest{
		CorrelationID:  req.CorrelationID,
		ProcessingCode: req.ProcessingCode,
		AccountID:      req.AccountID,
		OrgID:          req.OrgID,
		Impacts:        impacts,
	})
	if err != nil {
		return err
	}
	if status == http.StatusBadRequest {
		var errResp errorResponse
		if err := json.Unmarshal(raw, &errResp); err != nil {
			return domain.ErrInvalidDependencyResponse
		}
		if errResp.Code == "ERR0003" &&
			strings.Contains(strings.ToLower(errResp.Error), "insuficient balance") {
			return domain.ErrInsufficientBalance
		}
		return domain.ErrInvalidDependencyResponse
	}
	if status != http.StatusOK {
		return domain.ErrInvalidDependencyResponse
	}
	if len(bytes.TrimSpace(raw)) > 0 {
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			return domain.ErrInvalidDependencyResponse
		}
	}
	return nil
}
