package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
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

func validRequestBody() map[string]any {
	return map[string]any{
		"mti":                         "0100",
		"pan":                         "4111111111111111",
		"processing_code":             "003000",
		"transaction_amount":          1234,
		"transmission_date_time":      "1227120000",
		"stan":                        "000123",
		"local_time_date":             "1200001227",
		"expiration_date":             "3012",
		"mcc":                         "5411",
		"pos_entry_mode":              "051",
		"card_sequence_number":        "001",
		"pos_condition_code":          "00",
		"track_2_data":                "4111111111111111=30121010000000000000",
		"rrn":                         "123456789012",
		"terminal_id":                 "TERM0001",
		"merchant_id":                 "MERCHANT0000001",
		"card_acceptor_name_location": "LOJA EXEMPLO SAO PAULO BR",
		"currency_code":               "986",
		"pin_data":                    "ABCDEF0123456789",
		"icc_emv_system_related_data": "9F2608A1B2C3D4E5F607",
	}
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
		ResponseMTI:             "0110",
		AuthorizationIDResponse: "ABC123",
		ResponseCode:            "00",
	}}
	s := New(&fakeHealth{}, uc)
	body, err := json.Marshal(validRequestBody())
	require.NoError(t, err)
	start := time.Now()

	rec := doAuthorizeRequest(t, s, body, map[string]string{"x-cid": "cid-123"})

	require.Equal(t, http.StatusCreated, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.JSONEq(t, `{"mti":"0110","authorization_id_response":"ABC123","response_code":"00"}`, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), `"authorization_id"`)

	require.Equal(t, 1, uc.calls)
	assert.Equal(t, "cid-123", uc.input.XCID)
	assert.Equal(t, "TN-12345678", uc.input.XTenant)
	assert.Equal(t, "0100", uc.input.MTI)
	assert.Equal(t, "4111111111111111", uc.input.PAN)
	assert.Equal(t, "003000", uc.input.ProcessingCode)
	assert.Equal(t, int64(1234), uc.input.TransactionAmount)
	assert.Equal(t, "1227120000", uc.input.TransmissionDateTime)
	assert.Equal(t, "000123", uc.input.STAN)
	assert.Equal(t, "1200001227", uc.input.LocalTimeDate)
	assert.Equal(t, "3012", uc.input.ExpirationDate)
	assert.Equal(t, "5411", uc.input.MCC)
	assert.Equal(t, "051", uc.input.POSEntryMode)
	assert.Equal(t, "001", uc.input.CardSequenceNumber)
	assert.Equal(t, "00", uc.input.POSConditionCode)
	assert.Equal(t, "4111111111111111=30121010000000000000", uc.input.Track2Data)
	assert.Equal(t, "123456789012", uc.input.RRN)
	assert.Equal(t, "TERM0001", uc.input.TerminalID)
	assert.Equal(t, "MERCHANT0000001", uc.input.MerchantID)
	assert.Equal(t, "LOJA EXEMPLO SAO PAULO BR", uc.input.CardAcceptorNameLocation)
	assert.Equal(t, "986", uc.input.CurrencyCode)
	assert.Equal(t, "ABCDEF0123456789", uc.input.PinData)
	assert.Equal(t, "9F2608A1B2C3D4E5F607", uc.input.ICCEMVSystemRelatedData)
	assert.WithinDuration(t, start.Add(2*time.Second), uc.deadline, 200*time.Millisecond)
}

func TestAuthorize_BusinessRefusalsOmitAuthorizationID(t *testing.T) {
	for _, code := range []string{"55", "05", "51", "94"} {
		t.Run(code, func(t *testing.T) {
			uc := &fakeAuthorize{result: ports.AuthorizeResult{ResponseMTI: "0110", ResponseCode: code}}
			s := New(&fakeHealth{}, uc)
			body, err := json.Marshal(validRequestBody())
			require.NoError(t, err)

			rec := doAuthorizeRequest(t, s, body, nil)

			require.Equal(t, http.StatusCreated, rec.Code)
			var resp map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
			assert.Equal(t, map[string]any{"mti": "0110", "response_code": code}, resp)
			assert.NotContains(t, rec.Body.String(), "authorization_id_response")
		})
	}
}

func TestAuthorize_ResponseMTI0410(t *testing.T) {
	uc := &fakeAuthorize{result: ports.AuthorizeResult{
		ResponseMTI:             "0410",
		AuthorizationIDResponse: "ABC123",
		ResponseCode:            "00",
	}}
	s := New(&fakeHealth{}, uc)
	body, err := json.Marshal(validRequestBody())
	require.NoError(t, err)

	rec := doAuthorizeRequest(t, s, body, nil)

	require.Equal(t, http.StatusCreated, rec.Code)
	assert.JSONEq(t, `{"mti":"0410","authorization_id_response":"ABC123","response_code":"00"}`, rec.Body.String())
}

func TestAuthorize_InvalidPayload(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"malformed json", `{"pan":`},
		{"empty body", ``},
		{"null", `null`},
		{"array", `[]`},
		{"trailing json", `{"pan":"1"} {"pan":"2"}`},
		{"amount float", `{"transaction_amount":12.34}`},
		{"amount string", `{"transaction_amount":"1234"}`},
		{"amount bool", `{"transaction_amount":true}`},
		{"pan number", `{"pan":4111111111111111}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &fakeAuthorize{result: ports.AuthorizeResult{ResponseCode: "00"}}
			s := New(&fakeHealth{}, uc)

			rec := doAuthorizeRequest(t, s, []byte(tt.body), nil)

			require.Equal(t, http.StatusBadRequest, rec.Code)
			assert.JSONEq(t, `{"error":"invalid payload"}`, rec.Body.String())
			assert.Equal(t, 0, uc.calls)
		})
	}
}

func TestAuthorize_ValidationError(t *testing.T) {
	uc := &fakeAuthorize{err: &domain.ValidationError{Field: "pan"}}
	s := New(&fakeHealth{}, uc)
	body, err := json.Marshal(validRequestBody())
	require.NoError(t, err)

	rec := doAuthorizeRequest(t, s, body, nil)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	assert.JSONEq(t, `{"error":"validation failed: pan"}`, rec.Body.String())
}

func TestAuthorize_ValidationErrorMTI(t *testing.T) {
	uc := &fakeAuthorize{err: &domain.ValidationError{Field: "mti"}}
	s := New(&fakeHealth{}, uc)
	body, err := json.Marshal(validRequestBody())
	require.NoError(t, err)

	rec := doAuthorizeRequest(t, s, body, nil)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	assert.JSONEq(t, `{"error":"validation failed: mti"}`, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), `"mti"`)
}

func TestAuthorize_DependencyErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
	}{
		{"timeout", domain.ErrDependencyTimeout, http.StatusGatewayTimeout, `{"error":"dependency timeout"}`},
		{"deadline exceeded", context.DeadlineExceeded, http.StatusGatewayTimeout, `{"error":"dependency timeout"}`},
		{"unavailable", domain.ErrDependencyUnavailable, http.StatusServiceUnavailable, `{"error":"dependency unavailable"}`},
		{"invalid response", domain.ErrInvalidDependencyResponse, http.StatusBadGateway, `{"error":"invalid dependency response"}`},
		{"internal", domain.ErrInternal, http.StatusInternalServerError, `{"error":"internal server error"}`},
		{"unmapped", errors.New("secret internal detail"), http.StatusInternalServerError, `{"error":"internal server error"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &fakeAuthorize{err: tt.err}
			s := New(&fakeHealth{}, uc)
			body, err := json.Marshal(validRequestBody())
			require.NoError(t, err)

			rec := doAuthorizeRequest(t, s, body, nil)

			require.Equal(t, tt.wantStatus, rec.Code)
			assert.JSONEq(t, tt.wantBody, rec.Body.String())
			assert.NotContains(t, rec.Body.String(), `"mti"`)
			assert.NotContains(t, rec.Body.String(), "secret internal detail")
			assert.NotContains(t, rec.Body.String(), "4111111111111111")
			assert.NotContains(t, rec.Body.String(), "ABCDEF0123456789")
		})
	}
}

func TestAuthorize_RequiresTenant(t *testing.T) {
	uc := &fakeAuthorize{}
	s := New(&fakeHealth{}, uc)
	body, err := json.Marshal(validRequestBody())
	require.NoError(t, err)

	rec := doAuthorizeRequest(t, s, body, map[string]string{"x-tenant": ""})

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Equal(t, 0, uc.calls)
}

func TestAuthorize_MissingUseCaseReturnsInternalError(t *testing.T) {
	s := New(&fakeHealth{})
	body, err := json.Marshal(validRequestBody())
	require.NoError(t, err)

	rec := doAuthorizeRequest(t, s, body, nil)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.JSONEq(t, `{"error":"internal server error"}`, rec.Body.String())
}
