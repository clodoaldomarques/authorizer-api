package antifraud

import (
	"context"
	"net/http"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/adapters/outbound/http/httpx"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
)

const path = "/v1/fraud-evaluations"

// Client calls the antifraud service.
type Client struct {
	http *httpx.Client
}

var _ ports.FraudEvaluator = (*Client)(nil)

func New(baseURL string, timeout time.Duration) *Client {
	return &Client{http: httpx.New(baseURL, timeout)}
}

type fraudRequest struct {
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

type fraudResponse struct {
	Approved *bool `json:"approved"`
}

func (c *Client) EvaluateFraud(ctx context.Context, auth domain.Authorization, meta ports.RequestMetadata) (bool, error) {
	status, raw, err := c.http.PostJSON(ctx, path, meta.CID, meta.Tenant, fraudRequest{
		MTI:                      auth.MTI,
		PAN:                      auth.PAN,
		ProcessingCode:           auth.ProcessingCode,
		TransactionAmount:        auth.TransactionAmount,
		CurrencyCode:             auth.CurrencyCode,
		MCC:                      auth.MCC,
		MerchantID:               auth.MerchantID,
		TerminalID:               auth.TerminalID,
		CardAcceptorNameLocation: auth.CardAcceptorNameLocation,
		RRN:                      auth.RRN,
		STAN:                     auth.STAN,
		TransmissionDateTime:     auth.TransmissionDateTime,
		LocalTimeDate:            auth.LocalTimeDate,
		POSEntryMode:             auth.POSEntryMode,
		POSConditionCode:         auth.POSConditionCode,
		CardSequenceNumber:       auth.CardSequenceNumber,
	})
	if err != nil {
		return false, err
	}
	if status != http.StatusOK {
		return false, domain.ErrInvalidDependencyResponse
	}

	var resp fraudResponse
	if err := httpx.DecodeJSON(raw, &resp); err != nil {
		return false, err
	}
	if resp.Approved == nil {
		return false, domain.ErrInvalidDependencyResponse
	}
	return *resp.Approved, nil
}
