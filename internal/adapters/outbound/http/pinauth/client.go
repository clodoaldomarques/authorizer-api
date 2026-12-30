package pinauth

import (
	"context"
	"net/http"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/adapters/outbound/http/httpx"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
)

const path = "/v1/pin-authentication"

// Client calls the PIN authentication service.
type Client struct {
	http *httpx.Client
}

var _ ports.PinAuthenticator = (*Client)(nil)

func New(baseURL string, timeout time.Duration) *Client {
	return &Client{http: httpx.New(baseURL, timeout)}
}

type pinRequest struct {
	MTI                     string `json:"mti"`
	PAN                     string `json:"pan"`
	PinData                 string `json:"pin_data"`
	CardSequenceNumber      string `json:"card_sequence_number"`
	Track2Data              string `json:"track_2_data"`
	ICCEMVSystemRelatedData string `json:"icc_emv_system_related_data"`
}

type pinResponse struct {
	Approved *bool `json:"approved"`
}

func (c *Client) AuthenticatePIN(ctx context.Context, auth domain.Authorization, meta ports.RequestMetadata) (bool, error) {
	status, raw, err := c.http.PostJSON(ctx, path, meta.CID, meta.Tenant, pinRequest{
		MTI:                     auth.MTI,
		PAN:                     auth.PAN,
		PinData:                 auth.PinData,
		CardSequenceNumber:      auth.CardSequenceNumber,
		Track2Data:              auth.Track2Data,
		ICCEMVSystemRelatedData: auth.ICCEMVSystemRelatedData,
	})
	if err != nil {
		return false, err
	}
	if status != http.StatusOK {
		return false, domain.ErrInvalidDependencyResponse
	}

	var resp pinResponse
	if err := httpx.DecodeJSON(raw, &resp); err != nil {
		return false, err
	}
	if resp.Approved == nil {
		return false, domain.ErrInvalidDependencyResponse
	}
	return *resp.Approved, nil
}
