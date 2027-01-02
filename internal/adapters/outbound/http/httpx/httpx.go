package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/core-sdk/pkg/otel/httpclient"
)

const (
	headerContentType = "Content-Type"
	headerCID         = "x-cid"
	headerTenant      = "x-tenant"
	maxResponseBytes  = 1 << 20
)

// Client is a small JSON HTTP helper shared by the outbound integration
// clients. It propagates correlation/tenant headers, applies the configured
// per-call timeout and classifies transport/HTTP failures into the domain
// sentinel errors without logging request or response bodies.
type Client struct {
	baseURL string
	timeout time.Duration
	http    *http.Client
}

// New returns a Client for the given base URL and per-call timeout.
func New(baseURL string, timeout time.Duration) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		timeout: timeout,
		http:    httpclient.Client(),
	}
}

// PostJSON sends body as JSON to path and returns the status code and raw
// response body. Technical failures (timeout, connection error, HTTP 5xx) are
// returned as domain sentinel errors. HTTP 4xx and 2xx responses are returned
// to the caller so each integration can apply its own business mapping.
func (c *Client) PostJSON(ctx context.Context, path, cid, tenant string, body any) (int, []byte, error) {
	if ctx != nil && ctx.Err() != nil {
		return 0, nil, domain.ErrDependencyTimeout
	}
	if c.baseURL == "" {
		return 0, nil, domain.ErrDependencyUnavailable
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return 0, nil, domain.ErrInternal
	}

	callCtx := ctx
	if callCtx == nil {
		callCtx = context.Background()
	}
	var cancel context.CancelFunc
	if c.timeout > 0 {
		callCtx, cancel = context.WithTimeout(callCtx, c.timeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, domain.ErrDependencyUnavailable
	}
	req.Header.Set(headerContentType, "application/json")
	if cid != "" {
		req.Header.Set(headerCID, cid)
	}
	req.Header.Set(headerTenant, tenant)

	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, classifyTransportError(callCtx, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return 0, nil, classifyTransportError(callCtx, err)
	}

	if resp.StatusCode >= 500 {
		return resp.StatusCode, raw, domain.ErrDependencyUnavailable
	}
	return resp.StatusCode, raw, nil
}

// DecodeJSON decodes a JSON body, returning ErrInvalidDependencyResponse on
// malformed content.
func DecodeJSON(raw []byte, out any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return domain.ErrInvalidDependencyResponse
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return domain.ErrInvalidDependencyResponse
	}
	return nil
}

func classifyTransportError(ctx context.Context, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return domain.ErrDependencyTimeout
	}
	if ctx != nil && ctx.Err() != nil {
		return domain.ErrDependencyTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return domain.ErrDependencyTimeout
	}
	return domain.ErrDependencyUnavailable
}
