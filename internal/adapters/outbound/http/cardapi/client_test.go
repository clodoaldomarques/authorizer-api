package cardapi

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

var sampleMeta = ports.RequestMetadata{CID: "cid-3", Tenant: "TN-12345678"}

func TestLookupAccountID(t *testing.T) {
	var got struct {
		PAN string `json:"pan"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/v1/cards/lookup", r.URL.Path)
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		assert.Equal(t, "cid-3", r.Header.Get("x-cid"))
		assert.Equal(t, "TN-12345678", r.Header.Get("x-tenant"))
		require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"account_id":"00000000-0000-4000-8000-000000000001"}`))
	}))
	defer srv.Close()

	client := New(srv.URL, time.Second)

	accountID, err := client.LookupAccountID(context.Background(), "4111111111111111", sampleMeta)

	require.NoError(t, err)
	assert.Equal(t, "00000000-0000-4000-8000-000000000001", accountID)
	assert.Equal(t, "4111111111111111", got.PAN)
}

func TestLookupAccountID_CardNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"card not found"}`))
	}))
	defer srv.Close()

	client := New(srv.URL, time.Second)

	accountID, err := client.LookupAccountID(context.Background(), "4111111111111111", sampleMeta)

	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrCardNotFound)
	assert.Empty(t, accountID)
}

func TestLookupAccountID_Errors(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantErr    error
		serverWait time.Duration
		timeout    time.Duration
	}{
		{"unexpected 400", http.StatusBadRequest, `{"error":"bad"}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"unexpected 401", http.StatusUnauthorized, `{}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"server error 500", http.StatusInternalServerError, `{}`, domain.ErrDependencyUnavailable, 0, time.Second},
		{"service unavailable 503", http.StatusServiceUnavailable, `{}`, domain.ErrDependencyUnavailable, 0, time.Second},
		{"invalid json", http.StatusOK, `not-json`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"null account id", http.StatusOK, `{"account_id":null}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"invalid uuid", http.StatusOK, `{"account_id":"not-a-uuid"}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"uppercase uuid", http.StatusOK, `{"account_id":"00000000-0000-4000-8000-00000000000A"}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"missing account id", http.StatusOK, `{}`, domain.ErrInvalidDependencyResponse, 0, time.Second},
		{"timeout", http.StatusOK, `{"account_id":"00000000-0000-4000-8000-000000000001"}`, domain.ErrDependencyTimeout, 150 * time.Millisecond, 30 * time.Millisecond},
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

			accountID, err := client.LookupAccountID(context.Background(), "4111111111111111", sampleMeta)

			require.Error(t, err)
			assert.ErrorIs(t, err, tt.wantErr)
			assert.Empty(t, accountID)
		})
	}
}
