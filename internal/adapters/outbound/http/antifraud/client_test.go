package antifraud

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/adapters/pismowire"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sampleRequestJSON = `{
  "id": "1111",
  "entity": "transaction",
  "fields": {
    "mti": "0100",
    "card_id": 1234,
    "account_id": 5678,
    "amount_local": 10,
    "amount_settlement": 10.5,
    "transaction_timestamp": "2019-05-09 15:52:00",
    "processing_code": "00",
    "currency": "986",
    "cardholder_postal_code": 12345,
    "authorization_code": "ABCD12",
    "response_code": "00",
    "original_network_data": {},
    "cardholder_street_number": 999,
    "cardholder_street_address": "Production St."
  },
  "card_metadata": {
    "arbitrary": {"nested": true},
    "additional_service_request_data": {"account_name_request": "I"},
    "account_owner_data": [{
      "account_owner_type": "PRIMARY_OWNER",
      "additional_service_result_data": {"account_name_request_result": "NAME_MATCH_PERFORMED"}
    }]
  }
}`

func sampleRequest(t *testing.T) domain.Authorization {
	t.Helper()
	auth, err := pismowire.DecodeAndValidate([]byte(sampleRequestJSON))
	require.NoError(t, err)
	return auth
}

var sampleMeta = ports.RequestMetadata{CID: "cid-2", Tenant: "TN-12345678"}

func TestEvaluateFraud(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		approved bool
	}{
		{"approved", `{"approved":true}`, true},
		{"rejected", `{"approved":false}`, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got map[string]json.RawMessage
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, "/v1/fraud-evaluations", r.URL.Path)
				assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
				assert.Equal(t, "cid-2", r.Header.Get("x-cid"))
				assert.Equal(t, "TN-12345678", r.Header.Get("x-tenant"))
				require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			client := New(srv.URL, time.Second)
			req := sampleRequest(t)

			approved, err := client.EvaluateFraud(context.Background(), req, sampleMeta)

			require.NoError(t, err)
			assert.Equal(t, tt.approved, approved)
			assert.Contains(t, got, "id")
			assert.Contains(t, got, "entity")
			assert.Contains(t, got, "fields")
			assert.Contains(t, got, "card_metadata")
			assert.JSONEq(t, `"1111"`, string(got["id"]))
			assert.JSONEq(t, `"transaction"`, string(got["entity"]))
			var fields map[string]any
			require.NoError(t, json.Unmarshal(got["fields"], &fields))
			assert.Equal(t, "0100", fields["mti"])
			assert.Equal(t, float64(5678), fields["account_id"])
			assert.Equal(t, "00", fields["response_code"])
			assert.JSONEq(t, `{"arbitrary":{"nested":true},"additional_service_request_data":{"account_name_request":"I"},"account_owner_data":[{"account_owner_type":"PRIMARY_OWNER","additional_service_result_data":{"account_name_request_result":"NAME_MATCH_PERFORMED"}}]}`, string(got["card_metadata"]))
		})
	}
}

func TestEvaluateFraud_Errors(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantErr    error
		serverWait time.Duration
		timeout    time.Duration
	}{
		{"unexpected 400", http.StatusBadRequest, `{"error":"bad"}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"unprocessable 422", http.StatusUnprocessableEntity, `{}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"server error 500", http.StatusInternalServerError, `{}`, domain.ErrDependencyUnavailable, 0, time.Second},
		{"service unavailable 503", http.StatusServiceUnavailable, `{}`, domain.ErrDependencyUnavailable, 0, time.Second},
		{"invalid json", http.StatusOK, `not-json`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"wrong type", http.StatusOK, `{"approved":1}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"missing approved", http.StatusOK, `{}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"timeout", http.StatusOK, `{"approved":true}`, domain.ErrDependencyTimeout, 150 * time.Millisecond, 30 * time.Millisecond},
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

			approved, err := client.EvaluateFraud(context.Background(), sampleRequest(t), sampleMeta)

			require.Error(t, err)
			assert.ErrorIs(t, err, tt.wantErr)
			assert.False(t, approved)
		})
	}
}
