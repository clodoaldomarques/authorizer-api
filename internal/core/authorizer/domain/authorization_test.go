package domain

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validInput() AuthorizationInput {
	return AuthorizationInput{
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
	}
}

func TestAuthorizationInputValidate(t *testing.T) {
	require.NoError(t, validInput().Validate())

	tests := []struct {
		name   string
		mutate func(*AuthorizationInput)
		field  string
	}{
		{"mti empty", func(in *AuthorizationInput) { in.MTI = "" }, "mti"},
		{"mti short", func(in *AuthorizationInput) { in.MTI = "010" }, "mti"},
		{"mti long", func(in *AuthorizationInput) { in.MTI = "01000" }, "mti"},
		{"mti non digit", func(in *AuthorizationInput) { in.MTI = "01A0" }, "mti"},
		{"mti must start with zero", func(in *AuthorizationInput) { in.MTI = "1100" }, "mti"},
		{"pan empty", func(in *AuthorizationInput) { in.PAN = "" }, "pan"},
		{"pan too long", func(in *AuthorizationInput) { in.PAN = strings.Repeat("1", 256) }, "pan"},
		{"processing_code short", func(in *AuthorizationInput) { in.ProcessingCode = "00300" }, "processing_code"},
		{"processing_code non digit", func(in *AuthorizationInput) { in.ProcessingCode = "00300A" }, "processing_code"},
		{"amount zero", func(in *AuthorizationInput) { in.TransactionAmount = 0 }, "transaction_amount"},
		{"amount negative", func(in *AuthorizationInput) { in.TransactionAmount = -1 }, "transaction_amount"},
		{"transmission month", func(in *AuthorizationInput) { in.TransmissionDateTime = "1327120000" }, "transmission_date_time"},
		{"transmission day", func(in *AuthorizationInput) { in.TransmissionDateTime = "1232120000" }, "transmission_date_time"},
		{"transmission hour", func(in *AuthorizationInput) { in.TransmissionDateTime = "1227240000" }, "transmission_date_time"},
		{"transmission minute", func(in *AuthorizationInput) { in.TransmissionDateTime = "1227126000" }, "transmission_date_time"},
		{"transmission second", func(in *AuthorizationInput) { in.TransmissionDateTime = "1227120060" }, "transmission_date_time"},
		{"transmission length", func(in *AuthorizationInput) { in.TransmissionDateTime = "122712000" }, "transmission_date_time"},
		{"transmission non digit", func(in *AuthorizationInput) { in.TransmissionDateTime = "122712000A" }, "transmission_date_time"},
		{"stan letters", func(in *AuthorizationInput) { in.STAN = "00012A" }, "stan"},
		{"local time hour", func(in *AuthorizationInput) { in.LocalTimeDate = "2400001227" }, "local_time_date"},
		{"local time minute", func(in *AuthorizationInput) { in.LocalTimeDate = "1260001227" }, "local_time_date"},
		{"local time second", func(in *AuthorizationInput) { in.LocalTimeDate = "1200601227" }, "local_time_date"},
		{"local date month", func(in *AuthorizationInput) { in.LocalTimeDate = "1200001327" }, "local_time_date"},
		{"local date day", func(in *AuthorizationInput) { in.LocalTimeDate = "1200001232" }, "local_time_date"},
		{"local date length", func(in *AuthorizationInput) { in.LocalTimeDate = "120000122" }, "local_time_date"},
		{"expiration month zero", func(in *AuthorizationInput) { in.ExpirationDate = "3000" }, "expiration_date"},
		{"expiration month invalid", func(in *AuthorizationInput) { in.ExpirationDate = "3013" }, "expiration_date"},
		{"expiration length", func(in *AuthorizationInput) { in.ExpirationDate = "301" }, "expiration_date"},
		{"expiration non digit", func(in *AuthorizationInput) { in.ExpirationDate = "30A0" }, "expiration_date"},
		{"mcc length", func(in *AuthorizationInput) { in.MCC = "541" }, "mcc"},
		{"mcc non digit", func(in *AuthorizationInput) { in.MCC = "54A1" }, "mcc"},
		{"pos entry mode length", func(in *AuthorizationInput) { in.POSEntryMode = "05" }, "pos_entry_mode"},
		{"pos entry mode non digit", func(in *AuthorizationInput) { in.POSEntryMode = "05A" }, "pos_entry_mode"},
		{"card sequence number length", func(in *AuthorizationInput) { in.CardSequenceNumber = "01" }, "card_sequence_number"},
		{"card sequence number non digit", func(in *AuthorizationInput) { in.CardSequenceNumber = "00A" }, "card_sequence_number"},
		{"pos condition code length", func(in *AuthorizationInput) { in.POSConditionCode = "0" }, "pos_condition_code"},
		{"pos condition code non digit", func(in *AuthorizationInput) { in.POSConditionCode = "0A" }, "pos_condition_code"},
		{"track2 empty", func(in *AuthorizationInput) { in.Track2Data = "" }, "track_2_data"},
		{"track2 too long", func(in *AuthorizationInput) { in.Track2Data = strings.Repeat("1", 256) }, "track_2_data"},
		{"rrn short", func(in *AuthorizationInput) { in.RRN = "12345678901" }, "rrn"},
		{"rrn too long", func(in *AuthorizationInput) { in.RRN = "1234567890123" }, "rrn"},
		{"rrn non alnum", func(in *AuthorizationInput) { in.RRN = "12345678901-" }, "rrn"},
		{"terminal id short", func(in *AuthorizationInput) { in.TerminalID = "TERM001" }, "terminal_id"},
		{"terminal id long", func(in *AuthorizationInput) { in.TerminalID = "TERM00012" }, "terminal_id"},
		{"merchant id short", func(in *AuthorizationInput) { in.MerchantID = "MERCHANT000000" }, "merchant_id"},
		{"merchant id long", func(in *AuthorizationInput) { in.MerchantID = "MERCHANT00000012" }, "merchant_id"},
		{"card acceptor empty", func(in *AuthorizationInput) { in.CardAcceptorNameLocation = "" }, "card_acceptor_name_location"},
		{"card acceptor too long", func(in *AuthorizationInput) { in.CardAcceptorNameLocation = strings.Repeat("A", 41) }, "card_acceptor_name_location"},
		{"currency short", func(in *AuthorizationInput) { in.CurrencyCode = "98" }, "currency_code"},
		{"currency non digit", func(in *AuthorizationInput) { in.CurrencyCode = "98A" }, "currency_code"},
		{"pin empty", func(in *AuthorizationInput) { in.PinData = "" }, "pin_data"},
		{"pin too long", func(in *AuthorizationInput) { in.PinData = strings.Repeat("1", 256) }, "pin_data"},
		{"icc empty", func(in *AuthorizationInput) { in.ICCEMVSystemRelatedData = "" }, "icc_emv_system_related_data"},
		{"icc too long", func(in *AuthorizationInput) { in.ICCEMVSystemRelatedData = strings.Repeat("1", 4097) }, "icc_emv_system_related_data"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := validInput()
			tt.mutate(&in)

			err := in.Validate()

			require.Error(t, err)
			assert.ErrorIs(t, err, ErrValidation)
			var verr *ValidationError
			require.True(t, errors.As(err, &verr))
			assert.Equal(t, tt.field, verr.Field)
			assert.Equal(t, "validation failed: "+tt.field, err.Error())
		})
	}
}

func TestAuthorizationInputValidateMTIAccepted(t *testing.T) {
	for _, mti := range []string{"0100", "0200", "0400"} {
		in := validInput()
		in.MTI = mti
		require.NoError(t, in.Validate(), "mti %s should be accepted", mti)
	}
}

func TestComputeAuthorizationID(t *testing.T) {
	auth := validInput().ToAuthorization()

	assert.Equal(t, "7f3583d1-5f41-513b-83f6-6d5a2922162c", auth.ComputeAuthorizationID())

	again := validInput().ToAuthorization()
	assert.Equal(t, auth.ComputeAuthorizationID(), again.ComputeAuthorizationID())

	outsideCanonical := validInput().ToAuthorization()
	outsideCanonical.PAN = "5555555555554444"
	outsideCanonical.PinData = "OTHERPIN"
	outsideCanonical.ICCEMVSystemRelatedData = "OTHEREMV"
	assert.Equal(t, auth.ComputeAuthorizationID(), outsideCanonical.ComputeAuthorizationID())

	changes := []struct {
		name   string
		mutate func(*Authorization)
	}{
		{"mti", func(a *Authorization) { a.MTI = "0200" }},
		{"processing_code", func(a *Authorization) { a.ProcessingCode = "003001" }},
		{"transaction_amount", func(a *Authorization) { a.TransactionAmount = 1235 }},
		{"transmission_date_time", func(a *Authorization) { a.TransmissionDateTime = "1227120001" }},
		{"stan", func(a *Authorization) { a.STAN = "000124" }},
		{"card_sequence_number", func(a *Authorization) { a.CardSequenceNumber = "002" }},
		{"terminal_id", func(a *Authorization) { a.TerminalID = "TERM0002" }},
		{"merchant_id", func(a *Authorization) { a.MerchantID = "MERCHANT0000002" }},
		{"rrn", func(a *Authorization) { a.RRN = "123456789013" }},
	}
	for _, tt := range changes {
		t.Run(tt.name, func(t *testing.T) {
			changed := auth
			tt.mutate(&changed)
			assert.NotEqual(t, auth.ComputeAuthorizationID(), changed.ComputeAuthorizationID())
		})
	}
}

func TestResponseMTI(t *testing.T) {
	assert.Equal(t, "0110", ResponseMTI("0100"))
	assert.Equal(t, "0210", ResponseMTI("0200"))
	assert.Equal(t, "0410", ResponseMTI("0400"))
	assert.Equal(t, "", ResponseMTI("1100"))
	assert.Equal(t, "", ResponseMTI(""))
}

func TestGenerateAuthorizationIDResponse(t *testing.T) {
	pattern := regexp.MustCompile(`^[A-Z0-9]{6}$`)
	for i := 0; i < 100; i++ {
		id, err := GenerateAuthorizationIDResponse()

		require.NoError(t, err)
		assert.True(t, pattern.MatchString(id), "unexpected id %q", id)
	}
}

func TestAuthorizationAmountBRL(t *testing.T) {
	tests := []struct {
		cents int64
		want  string
	}{
		{1234, "12.34"},
		{5, "0.05"},
		{100, "1.00"},
	}
	for _, tt := range tests {
		auth := Authorization{TransactionAmount: tt.cents}

		assert.Equal(t, decimal.RequireFromString(tt.want), auth.AmountBRL())
		assert.Equal(t, tt.want, auth.AmountBRLString())
	}
}

func TestMaskPAN(t *testing.T) {
	assert.Equal(t, "411111******1111", MaskPAN("4111111111111111"))
	assert.Equal(t, "**********", MaskPAN("1234567890"))
	assert.Equal(t, "", MaskPAN(""))
}
