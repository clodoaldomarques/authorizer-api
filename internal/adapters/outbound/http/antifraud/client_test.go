package antifraud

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

func sampleAuth() domain.Authorization {
	return domain.Authorization{
		MTI:                      "0100",
		PAN:                      "4111111111111111",
		ProcessingCode:           "003000",
		TransactionAmount:        1234,
		CurrencyCode:             "986",
		MCC:                      "5411",
		MerchantID:               "MERCHANT0000001",
		TerminalID:               "TERM0001",
		CardAcceptorNameLocation: "LOJA EXEMPLO SAO PAULO BR",
		RRN:                      "123456789012",
		STAN:                     "000123",
		TransmissionDateTime:     "1227120000",
		LocalTimeDate:            "1200001227",
		POSEntryMode:             "051",
		POSConditionCode:         "00",
		CardSequenceNumber:       "001",
	}
}

var sampleMeta = ports.RequestMetadata{CID: "cid-2", Tenant: "TN-12345678"}

type fraudBody struct {
	MTI                      string `json:"mti"`
	PAN                      string `json:"pan"`
	ProcessingCode           string `json:"processing_code"`
	TransactionAmount        int64  `json:"transaction_amount"`
	CurrencyCode             string `json:"currency_code"`
	MCC                      string `json:"mcc"`
	MerchantID               string `json:"merchant_id"`
	TerminalID               string `json:"terminal_id"`
	CardAcceptorNameLocation string `json:"card_acceptor_name_location"`
	RRN                      string `json:"rrn"`
	STAN                     string `json:"stan"`
	TransmissionDateTime     string `json:"transmission_date_time"`
	LocalTimeDate            string `json:"local_time_date"`
	POSEntryMode             string `json:"pos_entry_mode"`
	POSConditionCode         string `json:"pos_condition_code"`
	CardSequenceNumber       string `json:"card_sequence_number"`
}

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
			var got fraudBody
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

			approved, err := client.EvaluateFraud(context.Background(), sampleAuth(), sampleMeta)

			require.NoError(t, err)
			assert.Equal(t, tt.approved, approved)
			assert.Equal(t, fraudBody{
				MTI:                      "0100",
				PAN:                      "4111111111111111",
				ProcessingCode:           "003000",
				TransactionAmount:        1234,
				CurrencyCode:             "986",
				MCC:                      "5411",
				MerchantID:               "MERCHANT0000001",
				TerminalID:               "TERM0001",
				CardAcceptorNameLocation: "LOJA EXEMPLO SAO PAULO BR",
				RRN:                      "123456789012",
				STAN:                     "000123",
				TransmissionDateTime:     "1227120000",
				LocalTimeDate:            "1200001227",
				POSEntryMode:             "051",
				POSConditionCode:         "00",
				CardSequenceNumber:       "001",
			}, got)
		})
	}
}

func TestEvaluateFraud_PropagatesMTI0400(t *testing.T) {
	var got fraudBody
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"approved":true}`))
	}))
	defer srv.Close()

	auth := sampleAuth()
	auth.MTI = "0400"
	client := New(srv.URL, time.Second)

	approved, err := client.EvaluateFraud(context.Background(), auth, sampleMeta)

	require.NoError(t, err)
	assert.True(t, approved)
	assert.Equal(t, "0400", got.MTI)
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

			approved, err := client.EvaluateFraud(context.Background(), sampleAuth(), sampleMeta)

			require.Error(t, err)
			assert.ErrorIs(t, err, tt.wantErr)
			assert.False(t, approved)
		})
	}
}
