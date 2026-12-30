package httpx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPostJSONPropagatesHeadersAndBody(t *testing.T) {
	var gotCID, gotTenant, gotContentType string
	var gotBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCID = r.Header.Get("x-cid")
		gotTenant = r.Header.Get("x-tenant")
		gotContentType = r.Header.Get("Content-Type")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	client := New(srv.URL, time.Second)

	status, raw, err := client.PostJSON(context.Background(), "/v1/test", "cid-1", "TN-12345678", map[string]string{"id": "1111"})

	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, status)
	assert.JSONEq(t, `{"ok":true}`, string(raw))
	assert.Equal(t, "cid-1", gotCID)
	assert.Equal(t, "TN-12345678", gotTenant)
	assert.Equal(t, "application/json", gotContentType)
	assert.Equal(t, map[string]string{"id": "1111"}, gotBody)
}

func TestPostJSONClassifiesErrors(t *testing.T) {
	t.Run("server error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"boom"}`))
		}))
		defer srv.Close()

		_, _, err := New(srv.URL, time.Second).PostJSON(context.Background(), "/", "", "TN", map[string]string{})

		require.ErrorIs(t, err, domain.ErrDependencyUnavailable)
	})

	t.Run("client error is returned to caller", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"bad"}`))
		}))
		defer srv.Close()

		status, raw, err := New(srv.URL, time.Second).PostJSON(context.Background(), "/", "", "TN", map[string]string{})

		require.NoError(t, err)
		assert.Equal(t, http.StatusBadRequest, status)
		assert.JSONEq(t, `{"error":"bad"}`, string(raw))
	})

	t.Run("call timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(200 * time.Millisecond):
			case <-r.Context().Done():
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		_, _, err := New(srv.URL, 20*time.Millisecond).PostJSON(context.Background(), "/", "", "TN", map[string]string{})

		require.ErrorIs(t, err, domain.ErrDependencyTimeout)
	})

	t.Run("parent deadline takes precedence over call timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(200 * time.Millisecond):
			case <-r.Context().Done():
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()

		start := time.Now()
		_, _, err := New(srv.URL, time.Second).PostJSON(ctx, "/", "", "TN", map[string]string{})

		require.ErrorIs(t, err, domain.ErrDependencyTimeout)
		assert.Less(t, time.Since(start), 150*time.Millisecond)
	})

	t.Run("already expired context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, _, err := New("http://unused", time.Second).PostJSON(ctx, "/", "", "TN", map[string]string{})

		require.ErrorIs(t, err, domain.ErrDependencyTimeout)
	})

	t.Run("missing base url", func(t *testing.T) {
		_, _, err := New("", time.Second).PostJSON(context.Background(), "/", "", "TN", map[string]string{})

		require.ErrorIs(t, err, domain.ErrDependencyUnavailable)
	})
}

func TestDecodeJSON(t *testing.T) {
	var out map[string]bool
	require.ErrorIs(t, DecodeJSON(nil, &out), domain.ErrInvalidDependencyResponse)
	require.ErrorIs(t, DecodeJSON([]byte("not-json"), &out), domain.ErrInvalidDependencyResponse)
	require.NoError(t, DecodeJSON([]byte(`{"approved":true}`), &out))
	assert.True(t, out["approved"])
}
