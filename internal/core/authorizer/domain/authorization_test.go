package domain

import (
	"reflect"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecisions(t *testing.T) {
	assert.Equal(t, Decision{IsApproved: true, ResponseCode: "00"}, ApprovedDecision())
	assert.Equal(t, Decision{IsApproved: false, ResponseCode: "05", MerchantDenialCode: "03"}, FraudDeniedDecision())
	assert.Equal(t, Decision{IsApproved: false, ResponseCode: "51", MerchantDenialCode: "02"}, InsufficientBalanceDecision())
	assert.Equal(t, Decision{IsApproved: false, ResponseCode: "55", MerchantDenialCode: "03"}, AuthenticationDeniedDecision())
	assert.Equal(t, Decision{IsApproved: false, ResponseCode: "94", MerchantDenialCode: "03"}, DuplicateDecision())
}

func TestAuthorizationID(t *testing.T) {
	auth := Authorization{ID: "1111"}

	assert.Equal(t, "1111", auth.AuthorizationID())
}

func TestAuthorizationIsSingleDomainEntity(t *testing.T) {
	auth := Authorization{
		ID:           "1111",
		Entity:       "transaction",
		Decision:     ApprovedDecision(),
		CreatedAt:    time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC),
		CardMetadata: map[string]any{"arbitrary": true},
	}

	assert.Equal(t, "1111", auth.ID)
	assert.Equal(t, "transaction", auth.Entity)
	assert.Equal(t, ApprovedDecision(), auth.Decision)
	assert.False(t, auth.CreatedAt.IsZero())

	typ := reflect.TypeOf(auth)
	for i := 0; i < typ.NumField(); i++ {
		assert.NotContains(t, typ.Field(i).Name, "Transaction")
	}
	for _, name := range []string{
		"ID", "Entity", "Amount", "Timestamp", "Type", "ChipDate", "ChipType",
		"ChipCurrencyCode", "ChipApplicationCounter", "CardMetadata", "Decision", "CreatedAt",
	} {
		_, ok := typ.FieldByName(name)
		require.Truef(t, ok, "Authorization must expose field %s", name)
	}
	amountField, ok := typ.FieldByName("Amount")
	require.True(t, ok)
	assert.Equal(t, reflect.TypeOf((*decimal.Decimal)(nil)), amountField.Type)
	timestampField, ok := typ.FieldByName("Timestamp")
	require.True(t, ok)
	assert.Equal(t, reflect.TypeOf(time.Time{}), timestampField.Type)
}

func TestScalar(t *testing.T) {
	text := NewScalar("12345", false)
	assert.Equal(t, "12345", text.String())
	assert.False(t, text.IsNumeric())

	number := NewScalar("0", true)
	assert.Equal(t, "0", number.String())
	assert.True(t, number.IsNumeric())
}
