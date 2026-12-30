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
	"github.com/labstack/echo/v4"
)

const maxRequestBodyBytes = 1 << 20

type authorizeRequest struct {
	MTI                      string `json:"mti"`
	PAN                      string `json:"pan"`
	ProcessingCode           string `json:"processing_code"`
	TransactionAmount        int64  `json:"transaction_amount"`
	TransmissionDateTime     string `json:"transmission_date_time"`
	STAN                     string `json:"stan"`
	LocalTimeDate            string `json:"local_time_date"`
	ExpirationDate           string `json:"expiration_date"`
	MCC                      string `json:"mcc"`
	POSEntryMode             string `json:"pos_entry_mode"`
	CardSequenceNumber       string `json:"card_sequence_number"`
	POSConditionCode         string `json:"pos_condition_code"`
	Track2Data               string `json:"track_2_data"`
	RRN                      string `json:"rrn"`
	TerminalID               string `json:"terminal_id"`
	MerchantID               string `json:"merchant_id"`
	CardAcceptorNameLocation string `json:"card_acceptor_name_location"`
	CurrencyCode             string `json:"currency_code"`
	PinData                  string `json:"pin_data"`
	ICCEMVSystemRelatedData  string `json:"icc_emv_system_related_data"`
}

type authorizeResponse struct {
	MTI                     string `json:"mti"`
	AuthorizationIDResponse string `json:"authorization_id_response,omitempty"`
	ResponseCode            string `json:"response_code"`
}

type errorResponse struct {
	Error string `json:"error"`
}

// Authorize handles POST /v1/authorizations.
func (s *Server) Authorize(c echo.Context) error {
	ctx, cancel := context.WithTimeout(c.Request().Context(), domain.TotalAuthorizationTimeout)
	defer cancel()

	if s.authorize == nil {
		return c.JSON(http.StatusInternalServerError, errorResponse{Error: "internal server error"})
	}

	req, ok := bindAuthorizeRequest(c.Request())
	if !ok {
		return c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid payload"})
	}

	result, err := s.authorize.Authorize(ctx, ports.AuthorizeInput{
		AuthorizationInput: domain.AuthorizationInput{
			MTI:                      req.MTI,
			PAN:                      req.PAN,
			ProcessingCode:           req.ProcessingCode,
			TransactionAmount:        req.TransactionAmount,
			TransmissionDateTime:     req.TransmissionDateTime,
			STAN:                     req.STAN,
			LocalTimeDate:            req.LocalTimeDate,
			ExpirationDate:           req.ExpirationDate,
			MCC:                      req.MCC,
			POSEntryMode:             req.POSEntryMode,
			CardSequenceNumber:       req.CardSequenceNumber,
			POSConditionCode:         req.POSConditionCode,
			Track2Data:               req.Track2Data,
			RRN:                      req.RRN,
			TerminalID:               req.TerminalID,
			MerchantID:               req.MerchantID,
			CardAcceptorNameLocation: req.CardAcceptorNameLocation,
			CurrencyCode:             req.CurrencyCode,
			PinData:                  req.PinData,
			ICCEMVSystemRelatedData:  req.ICCEMVSystemRelatedData,
		},
		XCID:    strings.TrimSpace(c.Request().Header.Get("x-cid")),
		XTenant: auth.GetTenant(c, ""),
	})
	if err != nil {
		return writeAuthorizeError(c, ctx, err)
	}

	return c.JSON(http.StatusCreated, authorizeResponse{
		MTI:                     result.ResponseMTI,
		AuthorizationIDResponse: result.AuthorizationIDResponse,
		ResponseCode:            result.ResponseCode,
	})
}

func bindAuthorizeRequest(r *http.Request) (authorizeRequest, bool) {
	var req authorizeRequest
	if r.Body == nil {
		return req, false
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodyBytes+1))
	if err != nil || len(raw) > maxRequestBodyBytes {
		return req, false
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return req, false
	}
	if err := json.Unmarshal(trimmed, &req); err != nil {
		return req, false
	}
	return req, true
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
