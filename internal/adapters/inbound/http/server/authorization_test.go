package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/adapters/pismowire"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeAuthorize struct {
	calls    int
	input    ports.AuthorizeInput
	deadline time.Time
	result   ports.AuthorizeResult
	err      error
}

func (f *fakeAuthorize) Authorize(ctx context.Context, input ports.AuthorizeInput) (ports.AuthorizeResult, error) {
	f.calls++
	f.input = input
	f.deadline, _ = ctx.Deadline()
	return f.result, f.err
}

const validPismoJSON = `{
  "id": "1111",
  "entity": "transaction",
  "fields": {
    "mti": "0100",
    "card_id": 1234,
    "account_id": 1234,
    "amount_local": 10,
    "amount_settlement": 10,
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
    "arbitrary": {"nested": true}
  }
}`

func mutatePayload(t *testing.T, mutate func(root map[string]any, fields map[string]any)) []byte {
	t.Helper()
	var root map[string]any
	require.NoError(t, json.Unmarshal([]byte(validPismoJSON), &root))
	fields, ok := root["fields"].(map[string]any)
	require.True(t, ok)
	mutate(root, fields)
	raw, err := json.Marshal(root)
	require.NoError(t, err)
	return raw
}

func doAuthorizeRequest(t *testing.T, s *Server, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/authorizations", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-tenant", "TN-12345678")
	for k, v := range headers {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	rec := httptest.NewRecorder()
	s.http.ServeHTTP(rec, req)
	return rec
}

func TestAuthorize_Approved(t *testing.T) {
	uc := &fakeAuthorize{result: ports.AuthorizeResult{
		IsApproved:   true,
		ResponseCode: "00",
	}}
	s := New(&fakeHealth{}, uc)
	start := time.Now()

	rec := doAuthorizeRequest(t, s, []byte(validPismoJSON), map[string]string{"x-cid": "cid-123"})

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.Equal(t, "cid-123", rec.Header().Get("x-cid"))
	assert.JSONEq(t, `{"is_approved":true,"response_code":"00"}`, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "merchant_denial_code")
	assert.NotContains(t, rec.Body.String(), "mti")
	assert.NotContains(t, rec.Body.String(), "authorization_id")

	require.Equal(t, 1, uc.calls)
	assert.Equal(t, "cid-123", uc.input.XCID)
	assert.Equal(t, "TN-12345678", uc.input.XTenant)
	assert.Equal(t, "1111", uc.input.Authorization.ID)
	assert.Equal(t, "transaction", uc.input.Authorization.Entity)
	assert.Equal(t, "0100", uc.input.Authorization.MTI)
	assert.Equal(t, int64(1234), *uc.input.Authorization.AccountID)
	assert.Equal(t, "00", uc.input.Authorization.ProcessingCode)
	assert.Equal(t, map[string]any{"arbitrary": map[string]any{"nested": true}}, uc.input.Authorization.CardMetadata)
	assert.WithinDuration(t, start.Add(2*time.Second), uc.deadline, 200*time.Millisecond)
}

func TestAuthorize_BusinessRefusals(t *testing.T) {
	tests := []struct {
		name   string
		result ports.AuthorizeResult
		body   string
	}{
		{
			name: "fraud denied",
			result: ports.AuthorizeResult{
				IsApproved:         false,
				ResponseCode:       "05",
				MerchantDenialCode: "03",
			},
			body: `{"is_approved":false,"response_code":"05","merchant_denial_code":"03"}`,
		},
		{
			name: "insufficient balance",
			result: ports.AuthorizeResult{
				IsApproved:         false,
				ResponseCode:       "51",
				MerchantDenialCode: "02",
			},
			body: `{"is_approved":false,"response_code":"51","merchant_denial_code":"02"}`,
		},
		{
			name: "duplicate",
			result: ports.AuthorizeResult{
				IsApproved:         false,
				ResponseCode:       "94",
				MerchantDenialCode: "03",
			},
			body: `{"is_approved":false,"response_code":"94","merchant_denial_code":"03"}`,
		},
		{
			name: "authentication denied from real authenticator",
			result: ports.AuthorizeResult{
				IsApproved:         false,
				ResponseCode:       "55",
				MerchantDenialCode: "03",
			},
			body: `{"is_approved":false,"response_code":"55","merchant_denial_code":"03"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &fakeAuthorize{result: tt.result}
			s := New(&fakeHealth{}, uc)

			rec := doAuthorizeRequest(t, s, []byte(validPismoJSON), nil)

			require.Equal(t, http.StatusOK, rec.Code)
			assert.JSONEq(t, tt.body, rec.Body.String())
			cid := rec.Header().Get("x-cid")
			_, err := uuid.Parse(cid)
			assert.NoError(t, err)
			assert.Equal(t, cid, uc.input.XCID)
			assert.Equal(t, 1, uc.calls)
		})
	}
}

func TestAuthorize_GeneratedCID(t *testing.T) {
	uc := &fakeAuthorize{result: ports.AuthorizeResult{IsApproved: true, ResponseCode: "00"}}
	s := New(&fakeHealth{}, uc)

	rec := doAuthorizeRequest(t, s, []byte(validPismoJSON), nil)

	require.Equal(t, http.StatusOK, rec.Code)
	cid := rec.Header().Get("x-cid")
	require.NotEmpty(t, cid)
	_, err := uuid.Parse(cid)
	require.NoError(t, err)
	assert.Equal(t, cid, uc.input.XCID)
}

func TestAuthorize_ErrorResponses(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		status int
		body   string
	}{
		{
			name:   "validation field",
			err:    &pismowire.ValidationError{Field: "mti"},
			status: http.StatusBadRequest,
			body:   `{"error":"validation failed: mti"}`,
		},
		{
			name:   "generic validation",
			err:    pismowire.ErrValidation,
			status: http.StatusBadRequest,
			body:   `{"error":"invalid payload"}`,
		},
		{
			name:   "dependency timeout",
			err:    domain.ErrDependencyTimeout,
			status: http.StatusGatewayTimeout,
			body:   `{"error":"dependency timeout"}`,
		},
		{
			name:   "context deadline",
			err:    context.DeadlineExceeded,
			status: http.StatusGatewayTimeout,
			body:   `{"error":"dependency timeout"}`,
		},
		{
			name:   "dependency unavailable",
			err:    domain.ErrDependencyUnavailable,
			status: http.StatusServiceUnavailable,
			body:   `{"error":"dependency unavailable"}`,
		},
		{
			name:   "invalid dependency response",
			err:    domain.ErrInvalidDependencyResponse,
			status: http.StatusBadGateway,
			body:   `{"error":"invalid dependency response"}`,
		},
		{
			name:   "internal",
			err:    errors.New("boom"),
			status: http.StatusInternalServerError,
			body:   `{"error":"internal server error"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &fakeAuthorize{err: tt.err}
			s := New(&fakeHealth{}, uc)

			rec := doAuthorizeRequest(t, s, []byte(validPismoJSON), map[string]string{"x-cid": "cid-err"})

			assert.Equal(t, tt.status, rec.Code)
			assert.Equal(t, "cid-err", rec.Header().Get("x-cid"))
			assert.JSONEq(t, tt.body, rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "authorization_id")
			if tt.status != http.StatusBadRequest {
				assert.NotContains(t, rec.Body.String(), "mti")
			}
		})
	}
}

func TestAuthorize_ErrorWithGeneratedCID(t *testing.T) {
	s := New(&fakeHealth{}, &fakeAuthorize{err: domain.ErrDependencyUnavailable})

	rec := doAuthorizeRequest(t, s, []byte(validPismoJSON), nil)

	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	cid := rec.Header().Get("x-cid")
	_, err := uuid.Parse(cid)
	assert.NoError(t, err)
}

func TestAuthorize_InvalidPayloads(t *testing.T) {
	tests := []struct {
		name string
		body []byte
	}{
		{"malformed json", []byte(`{`)},
		{"empty body", nil},
		{"json array", []byte(`[]`)},
		{"legacy payload", []byte(`{"mti":"0100","pan":"4111111111111111","processing_code":"003000","transaction_amount":1234,"transmission_date_time":"1227120000","stan":"000123","local_time_date":"1200001227","expiration_date":"3012","mcc":"5411","pos_entry_mode":"051","card_sequence_number":"001","pos_condition_code":"00","track_2_data":"4111111111111111=30121010000000000000","rrn":"123456789012","terminal_id":"TERM0001","merchant_id":"MERCHANT0000001","card_acceptor_name_location":"LOJA","currency_code":"986","pin_data":"ABCDEF0123456789","icc_emv_system_related_data":"9F26"}`)},
		{"unknown envelope field", mutatePayload(t, func(root map[string]any, _ map[string]any) {
			root["unexpected"] = true
		})},
		{"unknown fields field", mutatePayload(t, func(_ map[string]any, fields map[string]any) {
			fields["unexpected"] = true
		})},
		{"body too large", bytes.Repeat([]byte("a"), maxRequestBodyBytes+1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &fakeAuthorize{result: ports.AuthorizeResult{IsApproved: true, ResponseCode: "00"}}
			s := New(&fakeHealth{}, uc)

			rec := doAuthorizeRequest(t, s, tt.body, map[string]string{"x-cid": "cid-bad"})

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Equal(t, "cid-bad", rec.Header().Get("x-cid"))
			assert.JSONEq(t, `{"error":"invalid payload"}`, rec.Body.String())
			assert.Equal(t, 0, uc.calls)
		})
	}
}

func TestAuthorize_ValidationErrors(t *testing.T) {
	required := []string{
		"mti", "card_id", "account_id", "amount_local", "amount_settlement",
		"transaction_timestamp", "processing_code", "currency", "authorization_code",
		"response_code", "original_network_data", "cardholder_postal_code",
		"cardholder_street_number", "cardholder_street_address",
	}
	for _, field := range required {
		t.Run("missing "+field, func(t *testing.T) {
			body := mutatePayload(t, func(_ map[string]any, fields map[string]any) {
				delete(fields, field)
			})
			uc := &fakeAuthorize{}
			s := New(&fakeHealth{}, uc)

			rec := doAuthorizeRequest(t, s, body, nil)

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.JSONEq(t, `{"error":"validation failed: `+field+`"}`, rec.Body.String())
			assert.Equal(t, 0, uc.calls)
			_, err := uuid.Parse(rec.Header().Get("x-cid"))
			assert.NoError(t, err)
		})
	}

	t.Run("invalid entity", func(t *testing.T) {
		body := mutatePayload(t, func(root map[string]any, _ map[string]any) {
			root["entity"] = "card"
		})
		uc := &fakeAuthorize{}
		s := New(&fakeHealth{}, uc)

		rec := doAuthorizeRequest(t, s, body, nil)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.JSONEq(t, `{"error":"validation failed: entity"}`, rec.Body.String())
		assert.Equal(t, 0, uc.calls)
	})

	t.Run("card metadata conditional", func(t *testing.T) {
		body := mutatePayload(t, func(root map[string]any, _ map[string]any) {
			root["card_metadata"] = map[string]any{
				"additional_service_request_data": map[string]any{"account_name_request": "I"},
			}
		})
		uc := &fakeAuthorize{}
		s := New(&fakeHealth{}, uc)

		rec := doAuthorizeRequest(t, s, body, nil)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.JSONEq(t, `{"error":"validation failed: account_name_request_result"}`, rec.Body.String())
		assert.Equal(t, 0, uc.calls)
	})
}

func TestAuthorize_ValidVariations(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(root map[string]any, fields map[string]any)
	}{
		{
			name: "processing code 6 digits",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["processing_code"] = "003000"
			},
		},
		{
			name: "timestamp with T",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["transaction_timestamp"] = "2019-05-09T15:52:00"
			},
		},
		{
			name: "postal code string",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["cardholder_postal_code"] = "12345"
			},
		},
		{
			name: "street number string",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["cardholder_street_number"] = "999"
			},
		},
		{
			name: "network score string",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["network_score"] = "0"
			},
		},
		{
			name: "network score number",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["network_score"] = 0
			},
		},
		{
			name: "entry mode omitted",
			mutate: func(_ map[string]any, fields map[string]any) {
				delete(fields, "entry_mode")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := mutatePayload(t, tt.mutate)
			uc := &fakeAuthorize{
				result: ports.AuthorizeResult{IsApproved: true, ResponseCode: "00"},
			}
			s := New(&fakeHealth{}, uc)

			rec := doAuthorizeRequest(t, s, body, nil)

			require.Equal(t, http.StatusOK, rec.Code)
			assert.JSONEq(t, `{"is_approved":true,"response_code":"00"}`, rec.Body.String())
		})
	}
}

func TestAuthorize_NilUseCase(t *testing.T) {
	s := New(&fakeHealth{}, nil)

	rec := doAuthorizeRequest(t, s, []byte(validPismoJSON), map[string]string{"x-cid": "cid-nil"})

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Equal(t, "cid-nil", rec.Header().Get("x-cid"))
	assert.JSONEq(t, `{"error":"internal server error"}`, rec.Body.String())
}

func TestAuthorize_RequiresTenant(t *testing.T) {
	uc := &fakeAuthorize{result: ports.AuthorizeResult{IsApproved: true, ResponseCode: "00"}}
	s := New(&fakeHealth{}, uc)

	req := httptest.NewRequest(http.MethodPost, "/v1/authorizations", strings.NewReader(validPismoJSON))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.http.ServeHTTP(rec, req)

	assert.NotEqual(t, http.StatusOK, rec.Code)
	assert.Equal(t, 0, uc.calls)
}
