package sns

import (
	"context"
	"fmt"
	"time"

	awsSNS "github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/clodoaldomarques/authorizer-api/config"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	coreSNS "github.com/clodoaldomarques/core-sdk/pkg/aws/sns"
	"github.com/google/uuid"
)

const eventTypeApproved = "authorization.approved"

// SNSAPI is the subset of the AWS SNS client used by Publisher.
type SNSAPI interface {
	Publish(ctx context.Context, params *awsSNS.PublishInput, optFns ...func(*awsSNS.Options)) (*awsSNS.PublishOutput, error)
	GetTopicAttributes(ctx context.Context, params *awsSNS.GetTopicAttributesInput, optFns ...func(*awsSNS.Options)) (*awsSNS.GetTopicAttributesOutput, error)
}

// Publisher publishes approved authorization events without logging the event
// payload (which contains PAN, PIN block, Track 2 and ICC/EMV data).
type Publisher struct {
	client   SNSAPI
	topicARN string
	now      func() time.Time
	newID    func() uuid.UUID
}

var (
	_ ports.EventPublisher = (*Publisher)(nil)
	_ ports.HealthChecker  = (*Publisher)(nil)
)

// NewPublisher builds a publisher backed by the AWS SNS client configured by
// core-sdk.
func NewPublisher(ctx context.Context, cfg *config.Config) *Publisher {
	return newPublisher(coreSNS.NewSNSClient(ctx, cfg), cfg.TopicARN())
}

func newPublisher(client SNSAPI, topicARN string) *Publisher {
	return &Publisher{
		client:   client,
		topicARN: topicARN,
		now:      func() time.Time { return time.Now().UTC() },
		newID:    func() uuid.UUID { return uuid.New() },
	}
}

type eventData struct {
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
	AuthorizationID          string `json:"authorization_id"`
	AuthorizationIDResponse  string `json:"authorization_id_response"`
	ResponseCode             string `json:"response_code"`
	CreatedAt                string `json:"created_at"`
	XCID                     string `json:"x_cid"`
	XTenant                  string `json:"x_tenant"`
}

func (p *Publisher) Publish(ctx context.Context, auth domain.Authorization, meta ports.RequestMetadata) error {
	event := coreSNS.Event{
		EventID:   p.newID(),
		EventType: eventTypeApproved,
		EventData: eventData{
			MTI:                      auth.MTI,
			PAN:                      auth.PAN,
			ProcessingCode:           auth.ProcessingCode,
			TransactionAmount:        auth.TransactionAmount,
			TransmissionDateTime:     auth.TransmissionDateTime,
			STAN:                     auth.STAN,
			LocalTimeDate:            auth.LocalTimeDate,
			ExpirationDate:           auth.ExpirationDate,
			MCC:                      auth.MCC,
			POSEntryMode:             auth.POSEntryMode,
			CardSequenceNumber:       auth.CardSequenceNumber,
			POSConditionCode:         auth.POSConditionCode,
			Track2Data:               auth.Track2Data,
			RRN:                      auth.RRN,
			TerminalID:               auth.TerminalID,
			MerchantID:               auth.MerchantID,
			CardAcceptorNameLocation: auth.CardAcceptorNameLocation,
			CurrencyCode:             auth.CurrencyCode,
			PinData:                  auth.PinData,
			ICCEMVSystemRelatedData:  auth.ICCEMVSystemRelatedData,
			AuthorizationID:          auth.AuthorizationID,
			AuthorizationIDResponse:  auth.AuthorizationIDResponse,
			ResponseCode:             auth.ResponseCode,
			CreatedAt:                auth.CreatedAt.UTC().Format(time.RFC3339),
			XCID:                     meta.CID,
			XTenant:                  meta.Tenant,
		},
		EventDate: p.now().UTC(),
	}

	_, err := p.client.Publish(ctx, &awsSNS.PublishInput{
		Message:  event.ToMessage(),
		TopicArn: stringPtr(p.topicARN),
	})
	if err != nil {
		return fmt.Errorf("publish authorization event: %w", err)
	}
	return nil
}

func stringPtr(value string) *string {
	return &value
}

// Health verifies that the configured SNS topic is reachable/accessible.
func (p *Publisher) Health(ctx context.Context) error {
	_, err := p.client.GetTopicAttributes(ctx, &awsSNS.GetTopicAttributesInput{
		TopicArn: stringPtr(p.topicARN),
	})
	return err
}
