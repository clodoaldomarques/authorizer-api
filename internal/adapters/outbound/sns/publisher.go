package sns

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	awsSNS "github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/clodoaldomarques/authorizer-api/config"
	"github.com/clodoaldomarques/authorizer-api/internal/adapters/pismowire"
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
// payload (which contains card metadata and cardholder data).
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
	ID                 string           `json:"id"`
	Entity             string           `json:"entity"`
	Fields             pismowire.Fields `json:"fields"`
	CardMetadata       json.RawMessage  `json:"card_metadata,omitempty"`
	IsApproved         bool             `json:"is_approved"`
	ResponseCode       string           `json:"response_code"`
	MerchantDenialCode string           `json:"merchant_denial_code,omitempty"`
	CreatedAt          string           `json:"created_at"`
	XCID               string           `json:"x_cid"`
	XTenant            string           `json:"x_tenant"`
}

func (p *Publisher) Publish(ctx context.Context, auth domain.Authorization, meta ports.RequestMetadata) error {
	wire := pismowire.FromDomain(auth)
	event := coreSNS.Event{
		EventID:   p.newID(),
		EventType: eventTypeApproved,
		EventData: eventData{
			ID:                 wire.ID,
			Entity:             wire.Entity,
			Fields:             wire.Fields,
			CardMetadata:       wire.CardMetadata,
			IsApproved:         auth.Decision.IsApproved,
			ResponseCode:       auth.Decision.ResponseCode,
			MerchantDenialCode: auth.Decision.MerchantDenialCode,
			CreatedAt:          auth.CreatedAt.UTC().Format(time.RFC3339),
			XCID:               meta.CID,
			XTenant:            meta.Tenant,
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
