package sns

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	awsSNS "github.com/aws/aws-sdk-go-v2/service/sns"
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

func sampleAuthorization() domain.Authorization {
	return domain.Authorization{
		MTI:                      "0100",
		PAN:                      "4111111111111111",
		ProcessingCode:           "003000",
		TransactionAmount:        1234,
		TransmissionDateTime:     "1227120000",
		STAN:                     "000123",
		LocalTimeDate:            "1200001227",
		ExpirationDate:           "3012",
		MCC:                      "5411",
		POSEntryMode:             "051",
		CardSequenceNumber:       "001",
		POSConditionCode:         "00",
		Track2Data:               "4111111111111111=30121010000000000000",
		RRN:                      "123456789012",
		TerminalID:               "TERM0001",
		MerchantID:               "MERCHANT0000001",
		CardAcceptorNameLocation: "LOJA EXEMPLO SAO PAULO BR",
		CurrencyCode:             "986",
		PinData:                  "ABCDEF0123456789",
		ICCEMVSystemRelatedData:  "9F2608A1B2C3D4E5F607",
		AuthorizationID:          "7f3583d1-5f41-513b-83f6-6d5a2922162c",
		AuthorizationIDResponse:  "ABC123",
		ResponseCode:             "00",
		CreatedAt:                time.Date(2026, 12, 27, 12, 0, 0, 123000000, time.UTC),
	}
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

	err := pub.Publish(context.Background(), sampleAuthorization(), ports.RequestMetadata{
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

	assert.Equal(t, "0100", envelope.EventData["mti"])
	assert.Equal(t, "4111111111111111", envelope.EventData["pan"])
	assert.Equal(t, "003000", envelope.EventData["processing_code"])
	assert.Equal(t, float64(1234), envelope.EventData["transaction_amount"])
	assert.Equal(t, "1227120000", envelope.EventData["transmission_date_time"])
	assert.Equal(t, "000123", envelope.EventData["stan"])
	assert.Equal(t, "1200001227", envelope.EventData["local_time_date"])
	assert.Equal(t, "3012", envelope.EventData["expiration_date"])
	assert.Equal(t, "5411", envelope.EventData["mcc"])
	assert.Equal(t, "051", envelope.EventData["pos_entry_mode"])
	assert.Equal(t, "001", envelope.EventData["card_sequence_number"])
	assert.Equal(t, "00", envelope.EventData["pos_condition_code"])
	assert.Equal(t, "4111111111111111=30121010000000000000", envelope.EventData["track_2_data"])
	assert.Equal(t, "123456789012", envelope.EventData["rrn"])
	assert.Equal(t, "TERM0001", envelope.EventData["terminal_id"])
	assert.Equal(t, "MERCHANT0000001", envelope.EventData["merchant_id"])
	assert.Equal(t, "LOJA EXEMPLO SAO PAULO BR", envelope.EventData["card_acceptor_name_location"])
	assert.Equal(t, "986", envelope.EventData["currency_code"])
	assert.Equal(t, "ABCDEF0123456789", envelope.EventData["pin_data"])
	assert.Equal(t, "9F2608A1B2C3D4E5F607", envelope.EventData["icc_emv_system_related_data"])
	assert.Equal(t, "7f3583d1-5f41-513b-83f6-6d5a2922162c", envelope.EventData["authorization_id"])
	assert.Equal(t, "ABC123", envelope.EventData["authorization_id_response"])
	assert.Equal(t, "00", envelope.EventData["response_code"])
	assert.Equal(t, "2026-12-27T12:00:00Z", envelope.EventData["created_at"])
	assert.Equal(t, "cid-123", envelope.EventData["x_cid"])
	assert.Equal(t, "TN-12345678", envelope.EventData["x_tenant"])
	assert.Len(t, envelope.EventData, 26)
}

func TestPublisherPublishError(t *testing.T) {
	fake := &fakeSNS{publishErr: errors.New("sns down")}
	pub := newPublisher(fake, "topic")

	err := pub.Publish(context.Background(), sampleAuthorization(), ports.RequestMetadata{})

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
