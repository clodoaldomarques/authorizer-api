package pinauth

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
		MTI:                     "0100",
		PAN:                     "4111111111111111",
		PinData:                 "ABCDEF0123456789",
		CardSequenceNumber:      "001",
		Track2Data:              "4111111111111111=30121010000000000000",
		ICCEMVSystemRelatedData: "9F2608A1B2C3D4E5F607",
	}
}

var sampleMeta = ports.RequestMetadata{CID: "cid-1", Tenant: "TN-12345678"}

func TestAuthenticatePIN(t *testing.T) {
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
			var got body
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, "/v1/pin-authentication", r.URL.Path)
				assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
				assert.Equal(t, "cid-1", r.Header.Get("x-cid"))
				assert.Equal(t, "TN-12345678", r.Header.Get("x-tenant"))
				require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			client := New(srv.URL, time.Second)

			approved, err := client.AuthenticatePIN(context.Background(), sampleAuth(), sampleMeta)

			require.NoError(t, err)
			assert.Equal(t, tt.approved, approved)
			assert.Equal(t, body{
				MTI:                     "0100",
				PAN:                     "4111111111111111",
				PinData:                 "ABCDEF0123456789",
				CardSequenceNumber:      "001",
				Track2Data:              "4111111111111111=30121010000000000000",
				ICCEMVSystemRelatedData: "9F2608A1B2C3D4E5F607",
			}, got)
		})
	}
}

func TestAuthenticatePIN_PropagatesMTI0400(t *testing.T) {
	var got body
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"approved":true}`))
	}))
	defer srv.Close()

	auth := sampleAuth()
	auth.MTI = "0400"
	client := New(srv.URL, time.Second)

	approved, err := client.AuthenticatePIN(context.Background(), auth, sampleMeta)

	require.NoError(t, err)
	assert.True(t, approved)
	assert.Equal(t, "0400", got.MTI)
}

type body struct {
	MTI                     string `json:"mti"`
	PAN                     string `json:"pan"`
	PinData                 string `json:"pin_data"`
	CardSequenceNumber      string `json:"card_sequence_number"`
	Track2Data              string `json:"track_2_data"`
	ICCEMVSystemRelatedData string `json:"icc_emv_system_related_data"`
}

func TestAuthenticatePIN_Errors(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantErr    error
		serverWait time.Duration
		timeout    time.Duration
	}{
		{"unexpected 400", http.StatusBadRequest, `{"error":"bad"}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"unauthorized 401", http.StatusUnauthorized, `{}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"server error 500", http.StatusInternalServerError, `{}`, domain.ErrDependencyUnavailable, 0, time.Second},
		{"service unavailable 503", http.StatusServiceUnavailable, `{}`, domain.ErrDependencyUnavailable, 0, time.Second},
		{"invalid json", http.StatusOK, `not-json`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"wrong type", http.StatusOK, `{"approved":"true"}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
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

			approved, err := client.AuthenticatePIN(context.Background(), sampleAuth(), sampleMeta)

			require.Error(t, err)
			assert.ErrorIs(t, err, tt.wantErr)
			assert.False(t, approved)
		})
	}
}

func TestAuthenticatePIN_UnavailableBaseURL(t *testing.T) {
	client := New("", time.Second)

	approved, err := client.AuthenticatePIN(context.Background(), sampleAuth(), sampleMeta)

	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrDependencyUnavailable)
	assert.False(t, approved)
}
