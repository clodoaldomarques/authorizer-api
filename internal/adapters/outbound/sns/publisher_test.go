package sns

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	awsSNS "github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/clodoaldomarques/authorizer-api/internal/adapters/pismowire"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeSNS struct {
	publishCalls int
	publishInput *awsSNS.PublishInput
	publishErr   error

	attrCalls int
	attrInput *awsSNS.GetTopicAttributesInput
	attrErr   error
}

func (f *fakeSNS) Publish(ctx context.Context, params *awsSNS.PublishInput, optFns ...func(*awsSNS.Options)) (*awsSNS.PublishOutput, error) {
	f.publishCalls++
	f.publishInput = params
	if f.publishErr != nil {
		return nil, f.publishErr
	}
	return &awsSNS.PublishOutput{MessageId: awsString("msg-1")}, nil
}

func (f *fakeSNS) GetTopicAttributes(ctx context.Context, params *awsSNS.GetTopicAttributesInput, optFns ...func(*awsSNS.Options)) (*awsSNS.GetTopicAttributesOutput, error) {
	f.attrCalls++
	f.attrInput = params
	if f.attrErr != nil {
		return nil, f.attrErr
	}
	return &awsSNS.GetTopicAttributesOutput{}, nil
}

func awsString(s string) *string { return &s }

const sampleRequestJSON = `{
  "id": "1111",
  "entity": "transaction",
  "fields": {
    "mti": "0100",
    "card_id": 1234,
    "account_id": 5678,
    "amount_transaction": 10,
    "amount_local": 10,
    "amount_settlement": 10.5,
    "transaction_timestamp": "2019-05-09 15:52:00",
    "processing_code": "00",
    "currency": "986",
    "card_type": "PLASTIC",
    "cardholder_postal_code": 12345,
    "authorization_code": "ABCD12",
    "incoming_authorization_code": "ABCD12",
    "response_code": "00",
    "network_score": "0",
    "original_network_data": {},
    "account_type": "30",
    "validation_results": [{"name": "ARQC", "status": "APPROVED"}],
    "program_id": 0,
    "token_id": 1234,
    "wallet_id": "1234",
    "cardholder_street_number": 999,
    "cardholder_street_address": "Production St.",
    "match_address": true,
    "match_postal_code": true,
    "no_address_data": false
  },
  "card_metadata": {
    "arbitrary": {"nested": true},
    "account_owner_data": [{"account_owner_type": "PRIMARY_OWNER"}],
    "additional_service_request_data": {"account_name_request": "I"},
    "additional_service_result_data": {"account_name_request_result": "NAME_MATCH_PERFORMED"}
  }
}`

func sampleAuthorization(t *testing.T) domain.Authorization {
	t.Helper()
	auth, err := pismowire.DecodeAndValidate([]byte(sampleRequestJSON))
	require.NoError(t, err)
	auth.Decision = domain.ApprovedDecision()
	auth.CreatedAt = time.Date(2026, 12, 27, 12, 0, 0, 123000000, time.UTC)
	return auth
}

type eventEnvelope struct {
	EventID   string         `json:"event_id"`
	EventType string         `json:"event_type"`
	EventData map[string]any `json:"event_data"`
	EventDate string         `json:"event_date"`
}

func TestPublisherPublish(t *testing.T) {
	fake := &fakeSNS{}
	pub := newPublisher(fake, "arn:aws:sns:us-east-1:000000000000:authorizer-api-sns-topic")
	fixedID := uuid.MustParse("550e8400-e29b-41d4-a716-446655440000")
	fixedNow := time.Date(2026, 12, 27, 12, 0, 1, 0, time.UTC)
	pub.newID = func() uuid.UUID { return fixedID }
	pub.now = func() time.Time { return fixedNow }

	auth := sampleAuthorization(t)
	err := pub.Publish(context.Background(), auth, ports.RequestMetadata{
		CID:    "cid-123",
		Tenant: "TN-12345678",
	})

	require.NoError(t, err)
	assert.Equal(t, 1, fake.publishCalls)
	require.NotNil(t, fake.publishInput)
	assert.Equal(t, "arn:aws:sns:us-east-1:000000000000:authorizer-api-sns-topic", *fake.publishInput.TopicArn)
	require.NotNil(t, fake.publishInput.Message)

	var envelope eventEnvelope
	require.NoError(t, json.Unmarshal([]byte(*fake.publishInput.Message), &envelope))

	assert.Equal(t, fixedID.String(), envelope.EventID)
	assert.Equal(t, "authorization.approved", envelope.EventType)
	assert.Equal(t, fixedNow.Format(time.RFC3339), envelope.EventDate)

	assert.Equal(t, "1111", envelope.EventData["id"])
	assert.Equal(t, "transaction", envelope.EventData["entity"])
	assert.Equal(t, true, envelope.EventData["is_approved"])
	assert.Equal(t, "00", envelope.EventData["response_code"])
	assert.NotContains(t, envelope.EventData, "merchant_denial_code")
	assert.Equal(t, "2026-12-27T12:00:00Z", envelope.EventData["created_at"])
	assert.Equal(t, "cid-123", envelope.EventData["x_cid"])
	assert.Equal(t, "TN-12345678", envelope.EventData["x_tenant"])
	assert.Len(t, envelope.EventData, 9)

	fields, ok := envelope.EventData["fields"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "0100", fields["mti"])
	assert.Equal(t, float64(5678), fields["account_id"])
	assert.Equal(t, "00", fields["response_code"])
	assert.Equal(t, float64(12345), fields["cardholder_postal_code"])
	assert.Equal(t, "0", fields["network_score"])
	assert.Equal(t, "ABCD12", fields["incoming_authorization_code"])
	assert.NotContains(t, fields, "network_response_code")

	cardMetadata, ok := envelope.EventData["card_metadata"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, map[string]any{"nested": true}, cardMetadata["arbitrary"])
}

func TestPublisherPublishError(t *testing.T) {
	fake := &fakeSNS{publishErr: errors.New("sns down")}
	pub := newPublisher(fake, "topic")

	err := pub.Publish(context.Background(), sampleAuthorization(t), ports.RequestMetadata{})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "sns down")
	assert.Equal(t, 1, fake.publishCalls)
}

func TestPublisherHealth(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		fake := &fakeSNS{}
		pub := newPublisher(fake, "arn:topic")

		require.NoError(t, pub.Health(context.Background()))
		assert.Equal(t, 1, fake.attrCalls)
		require.NotNil(t, fake.attrInput)
		assert.Equal(t, "arn:topic", *fake.attrInput.TopicArn)
	})

	t.Run("error", func(t *testing.T) {
		fake := &fakeSNS{attrErr: errors.New("topic missing")}
		pub := newPublisher(fake, "arn:topic")

		err := pub.Health(context.Background())

		require.EqualError(t, err, "topic missing")
	})
}
