package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	"github.com/clodoaldomarques/core-sdk/pkg/auth"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

const (
	maxRequestBodyBytes = 1 << 20
	headerCID           = "x-cid"
)

var errInvalidPayload = errors.New("invalid payload")

type authorizeResponse struct {
	IsApproved         bool   `json:"is_approved"`
	ResponseCode       string `json:"response_code"`
	MerchantDenialCode string `json:"merchant_denial_code,omitempty"`
}

type errorResponse struct {
	Error string `json:"error"`
}

// Authorize handles POST /v1/authorizations.
func (s *Server) Authorize(c echo.Context) error {
	cid := strings.TrimSpace(c.Request().Header.Get(headerCID))
	if cid == "" {
		cid = uuid.NewString()
	}
	c.Response().Header().Set(headerCID, cid)

	if s.authorize == nil {
		return c.JSON(http.StatusInternalServerError, errorResponse{Error: "internal server error"})
	}

	req, err := bindPismoRequest(c.Request())
	if err != nil {
		var validationErr *domain.ValidationError
		if errors.As(err, &validationErr) {
			return c.JSON(http.StatusBadRequest, errorResponse{Error: validationErr.Error()})
		}
		return c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid payload"})
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), domain.TotalAuthorizationTimeout)
	defer cancel()

	result, err := s.authorize.Authorize(ctx, ports.AuthorizeInput{
		Request: req,
		XCID:    cid,
		XTenant: auth.GetTenant(c, ""),
	})
	if err != nil {
		return writeAuthorizeError(c, ctx, err)
	}

	return c.JSON(http.StatusOK, authorizeResponse{
		IsApproved:         result.IsApproved,
		ResponseCode:       result.ResponseCode,
		MerchantDenialCode: result.MerchantDenialCode,
	})
}

func bindPismoRequest(r *http.Request) (domain.PismoRequest, error) {
	var req domain.PismoRequest
	if r.Body == nil {
		return req, errInvalidPayload
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodyBytes+1))
	if err != nil || len(raw) > maxRequestBodyBytes {
		return req, errInvalidPayload
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return req, errInvalidPayload
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return req, errInvalidPayload
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return req, errInvalidPayload
	}
	return req, nil
}

func writeAuthorizeError(c echo.Context, ctx context.Context, err error) error {
	var validationErr *domain.ValidationError
	switch {
	case errors.As(err, &validationErr):
		return c.JSON(http.StatusBadRequest, errorResponse{Error: validationErr.Error()})
	case errors.Is(err, domain.ErrValidation):
		return c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid payload"})
	case errors.Is(err, domain.ErrDependencyTimeout) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) ||
		(ctx != nil && ctx.Err() != nil):
		return c.JSON(http.StatusGatewayTimeout, errorResponse{Error: "dependency timeout"})
	case errors.Is(err, domain.ErrDependencyUnavailable):
		return c.JSON(http.StatusServiceUnavailable, errorResponse{Error: "dependency unavailable"})
	case errors.Is(err, domain.ErrInvalidDependencyResponse):
		return c.JSON(http.StatusBadGateway, errorResponse{Error: "invalid dependency response"})
	default:
		return c.JSON(http.StatusInternalServerError, errorResponse{Error: "internal server error"})
	}
}
