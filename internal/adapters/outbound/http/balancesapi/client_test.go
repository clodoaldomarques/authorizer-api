package balancesapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	sampleMeta = ports.RequestMetadata{CID: "cid-4", Tenant: "TN-12345678"}
	sampleReq  = ports.BalanceBlockRequest{
		CorrelationID:  "0f4d2b1a-6c3e-4d5f-8a9b-0c1d2e3f4a5b",
		ProcessingCode: "003000",
		AccountID:      "00000000-0000-4000-8000-000000000001",
		OrgID:          "TN-12345678",
		Amount:         "12.34",
	}
)

type impactBody struct {
	Balance   string   `json:"balance"`
	Operation string   `json:"operation"`
	Amount    string   `json:"amount"`
	Rules     []string `json:"rules"`
}

type entryBody struct {
	CorrelationID  string       `json:"correlation_id"`
	ProcessingCode string       `json:"processing_code"`
	AccountID      string       `json:"account_id"`
	OrgID          string       `json:"org_id"`
	Impacts        []impactBody `json:"impacts"`
}

func TestBlock(t *testing.T) {
	var got entryBody
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/v1/balances/accounts/entries", r.URL.Path)
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		assert.Equal(t, "cid-4", r.Header.Get("x-cid"))
		assert.Equal(t, "TN-12345678", r.Header.Get("x-tenant"))
		require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"account_id":"00000000-0000-4000-8000-000000000001","balances":{}}`))
	}))
	defer srv.Close()

	client := New(srv.URL, time.Second)

	err := client.Block(context.Background(), sampleReq, sampleMeta)

	require.NoError(t, err)
	assert.Equal(t, entryBody{
		CorrelationID:  "0f4d2b1a-6c3e-4d5f-8a9b-0c1d2e3f4a5b",
		ProcessingCode: "003000",
		AccountID:      "00000000-0000-4000-8000-000000000001",
		OrgID:          "TN-12345678",
		Impacts: []impactBody{
			{Balance: "available", Operation: "DEBIT", Amount: "12.34", Rules: []string{"consider_available_balance"}},
			{Balance: "blocked", Operation: "CREDIT", Amount: "12.34", Rules: []string{}},
		},
	}, got)
}

func TestReverse(t *testing.T) {
	var got entryBody
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"account_id":"00000000-0000-4000-8000-000000000001","balances":{}}`))
	}))
	defer srv.Close()

	client := New(srv.URL, time.Second)
	req := sampleReq
	req.Reversal = true

	err := client.Block(context.Background(), req, sampleMeta)

	require.NoError(t, err)
	assert.Equal(t, entryBody{
		CorrelationID:  "0f4d2b1a-6c3e-4d5f-8a9b-0c1d2e3f4a5b",
		ProcessingCode: "003000",
		AccountID:      "00000000-0000-4000-8000-000000000001",
		OrgID:          "TN-12345678",
		Impacts: []impactBody{
			{Balance: "available", Operation: "CREDIT", Amount: "12.34", Rules: []string{}},
			{Balance: "blocked", Operation: "DEBIT", Amount: "12.34", Rules: []string{"consider_blocked_balance"}},
		},
	}, got)
}

func TestBlock_InsufficientBalance(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"ERR0003","error":"insuficient balance"}`))
	}))
	defer srv.Close()

	client := New(srv.URL, time.Second)

	err := client.Block(context.Background(), sampleReq, sampleMeta)

	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrInsufficientBalance)
}

func TestBlock_Errors(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantErr    error
		serverWait time.Duration
		timeout    time.Duration
	}{
		{"400 other error", http.StatusBadRequest, `{"code":"ERR0001","error":"invalid account"}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"400 invalid json", http.StatusBadRequest, `not-json`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"400 same message other code", http.StatusBadRequest, `{"code":"ERR9999","error":"insuficient balance"}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"422", http.StatusUnprocessableEntity, `{}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"server error 500", http.StatusInternalServerError, `{}`, domain.ErrDependencyUnavailable, 0, time.Second},
		{"service unavailable 503", http.StatusServiceUnavailable, `{}`, domain.ErrDependencyUnavailable, 0, time.Second},
		{"200 invalid body", http.StatusOK, `not-json`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"timeout", http.StatusOK, `{}`, domain.ErrDependencyTimeout, 150 * time.Millisecond, 30 * time.Millisecond},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tt.serverWait > 0 {
					select {
					case <-time.After(tt.serverWait):
					case <-r.Context().Done():
					}
				}
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			client := New(srv.URL, tt.timeout)

			err := client.Block(context.Background(), sampleReq, sampleMeta)

			require.Error(t, err)
			assert.ErrorIs(t, err, tt.wantErr)
		})
	}
}

func TestBlock_EmptySuccessBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := New(srv.URL, time.Second)

	require.NoError(t, client.Block(context.Background(), sampleReq, sampleMeta))
}
