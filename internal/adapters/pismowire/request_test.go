package pismowire

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const samplePismoJSON = `{
  "id": "1111",
  "entity": "transaction",
  "fields": {
    "mti": "0100",
    "card_id": 1234,
    "account_id": 1234,
    "amount_transaction": 10,
    "amount_local": 10,
    "amount_settlement": 10,
    "transaction_timestamp": "2019-05-09 15:52:00",
    "processing_code": "00",
    "payment_card_brand": "Mastercard",
    "currency": "986",
    "merchant_id_code": "687555537877464",
    "merchant_name": "PISMO",
    "merchant_city": "SAO PAULO",
    "merchant_state_or_country_code": "BRA",
    "merchant_terminal_id": "12300004",
    "atc_chip": "43",
    "atc_database": "[748,652,998]",
    "cvv_data": "CVV_PRESENT",
    "entry_mode": "string",
    "mcc": "string",
    "card_type": "PLASTIC",
    "country_code": "076",
    "chip_validation": true,
    "postal_code": "31404",
    "chip_cryptogram_information_data": "80",
    "chip_transaction_date": "190425",
    "chip_transaction_type": "string",
    "chip_amount_authorized": "000000000010",
    "chip_transaction_currency_code": "0076",
    "chip_application_interchange_profile": "0076",
    "chip_terminal_country_code": "076",
    "chip_cardholder_verification_method": "420300",
    "chip_terminal_capabilities": "E0F0C8",
    "chip_amount_other": "string",
    "chip_application_transaction_counter": "3900",
    "cardholder_postal_code": 12345,
    "transaction_type": "00",
    "nsu": "15469",
    "retrieval_reference_number": "5600001085571",
    "authorization_code": "ABCD12",
    "incoming_authorization_code": "ABCD12",
    "response_code": "00",
    "terminal_capability": "string",
    "tvr": "0000248000",
    "cvr": "0110A040002A00000000000000000000FF",
    "number_of_installments": 3,
    "network_score": "0",
    "pos_postal_code": "22222222",
    "acquirer_code": "string",
    "denial_code": "CED",
    "financial_network_code": "ABC",
    "banknet_reference_number": "123456",
    "original_network_data": {},
    "cvv_presence": true,
    "password_present": true,
    "account_type": "30",
    "validation_results": [
      {
        "name": "ARQC",
        "status": "APPROVED",
        "reason": "NO_CRYPTOGRAM",
        "description": "No cryptogram present"
      }
    ],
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
    "olalongerkey1": "helloworld",
    "olalongerkey2": {
      "FgHiJ": "nestedValue2",
      "aBcDe": "nestedValue1"
    },
    "account_owner_data": [
      {
        "account_owner_type": "PRIMARY_OWNER",
        "account_owner_name_first": "FirstName",
        "account_owner_name_middle": "MiddleName",
        "account_owner_name_last": "LastName",
        "additional_service_result_data": {
          "account_name_request_result": "NAME_MATCH_PERFORMED",
          "full_name_account_match_decision": "MATCH",
          "last_name_account_match_decision": "MATCH",
          "middle_name_account_match_decision": "MATCH",
          "first_name_account_match_decision": "MATCH"
        }
      }
    ],
    "additional_service_request_data": {
      "account_name_request": "I"
    }
  }
}`

func decodeRequest(t *testing.T, raw string) (Request, error) {
	t.Helper()
	var req Request
	err := json.Unmarshal([]byte(raw), &req)
	return req, err
}

func validRequest(t *testing.T) Request {
	t.Helper()
	req, err := decodeRequest(t, samplePismoJSON)
	require.NoError(t, err)
	require.NoError(t, req.Validate())
	return req
}

func mutateRequest(t *testing.T, mutate func(root map[string]any, fields map[string]any)) string {
	t.Helper()
	var root map[string]any
	require.NoError(t, json.Unmarshal([]byte(samplePismoJSON), &root))
	fields, ok := root["fields"].(map[string]any)
	require.True(t, ok)
	mutate(root, fields)
	raw, err := json.Marshal(root)
	require.NoError(t, err)
	return string(raw)
}

func TestSampleRequestValidate(t *testing.T) {
	req := validRequest(t)

	assert.Equal(t, "1111", req.ID)
	assert.Equal(t, "transaction", req.Entity)
	assert.Equal(t, "0100", req.Fields.MTI)
	assert.Equal(t, int64(1234), *req.Fields.CardID)
	assert.Equal(t, int64(1234), *req.Fields.AccountID)
	assert.Equal(t, "10.00", req.Fields.AmountSettlement.Decimal.StringFixed(2))
	assert.Equal(t, "0", req.Fields.NetworkScore.Decimal.String())
	assert.Equal(t, "12345", req.Fields.CardholderPostalCode.String())
	assert.Equal(t, "999", req.Fields.CardholderStreetNumber.String())

	auth, err := req.ToDomain()
	require.NoError(t, err)
	assert.Equal(t, "1111", auth.ID)
	assert.Equal(t, "transaction", auth.Entity)
	assert.Equal(t, int64(1234), *auth.AccountID)
	assert.Equal(t, "10.00", auth.Amount.StringFixed(2))
	assert.Equal(t, "10.00", auth.AmountSettlement.StringFixed(2))
	assert.Equal(t, "2019-05-09 15:52:00", auth.Timestamp.Format("2006-01-02 15:04:05"))
	assert.Equal(t, "190425", *auth.ChipDate)
	assert.Equal(t, "string", *auth.ChipType)
	assert.Equal(t, "0076", *auth.ChipCurrencyCode)
	assert.Equal(t, "3900", *auth.ChipApplicationCounter)
	assert.Equal(t, "00", *auth.Type)
	assert.Equal(t, "0", auth.NetworkScore.String())
	assert.Equal(t, "12345", auth.CardholderPostalCode.String())
	assert.Equal(t, "999", auth.CardholderStreetNumber.String())
	assert.NotEmpty(t, auth.CardMetadata["account_owner_data"])
	assert.NotEmpty(t, auth.CardMetadata["additional_service_request_data"])
}

func TestKnownSampleVariationsAccepted(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(root map[string]any, fields map[string]any)
	}{
		{
			name: "processing code 6 digits",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["processing_code"] = "003000"
			},
		},
		{
			name: "processing code 00",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["processing_code"] = "00"
			},
		},
		{
			name: "entry mode omitted",
			mutate: func(_ map[string]any, fields map[string]any) {
				delete(fields, "entry_mode")
			},
		},
		{
			name: "cardholder postal code string",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["cardholder_postal_code"] = "12345"
			},
		},
		{
			name: "cardholder postal code number",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["cardholder_postal_code"] = 12345
			},
		},
		{
			name: "street number string",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["cardholder_street_number"] = "999"
			},
		},
		{
			name: "network score number",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["network_score"] = 0
			},
		},
		{
			name: "network score string",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["network_score"] = "0"
			},
		},
		{
			name: "transaction timestamp with T",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["transaction_timestamp"] = "2019-05-09T15:52:00"
			},
		},
		{
			name: "transaction timestamp with space",
			mutate: func(_ map[string]any, fields map[string]any) {
				fields["transaction_timestamp"] = "2019-05-09 15:52:00"
			},
		},
		{
			name: "card metadata arbitrary keys",
			mutate: func(root map[string]any, _ map[string]any) {
				root["card_metadata"].(map[string]any)["arbitrary"] = map[string]any{"nested": true}
			},
		},
		{
			name: "optional fields omitted",
			mutate: func(_ map[string]any, fields map[string]any) {
				delete(fields, "amount_transaction")
				delete(fields, "cvv_data")
				delete(fields, "validation_results")
				delete(fields, "network_score")
				delete(fields, "incoming_authorization_code")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := mutateRequest(t, tt.mutate)
			req, err := decodeRequest(t, raw)
			require.NoError(t, err)
			assert.NoError(t, req.Validate())
		})
	}
}

func TestRequiredFieldValidation(t *testing.T) {
	required := []string{
		"mti", "card_id", "account_id", "amount_local", "amount_settlement",
		"transaction_timestamp", "processing_code", "currency", "authorization_code",
		"response_code", "original_network_data", "cardholder_postal_code",
		"cardholder_street_number", "cardholder_street_address",
	}
	for _, field := range required {
		t.Run("missing "+field, func(t *testing.T) {
			raw := mutateRequest(t, func(_ map[string]any, fields map[string]any) {
				delete(fields, field)
			})
			req, err := decodeRequest(t, raw)
			require.NoError(t, err)
			err = req.Validate()
			require.Error(t, err)
			assert.ErrorIs(t, err, ErrValidation)
			var validationErr *ValidationError
			require.ErrorAs(t, err, &validationErr)
			assert.Equal(t, field, validationErr.Field)
		})
	}
}

func TestEnvelopeValidation(t *testing.T) {
	t.Run("empty id", func(t *testing.T) {
		raw := mutateRequest(t, func(root map[string]any, _ map[string]any) {
			root["id"] = "  "
		})
		req, err := decodeRequest(t, raw)
		require.NoError(t, err)
		err = req.Validate()
		require.Error(t, err)
		assert.Equal(t, "id", err.(*ValidationError).Field)
	})

	t.Run("invalid entity", func(t *testing.T) {
		raw := mutateRequest(t, func(root map[string]any, _ map[string]any) {
			root["entity"] = "card"
		})
		req, err := decodeRequest(t, raw)
		require.NoError(t, err)
		err = req.Validate()
		require.Error(t, err)
		assert.Equal(t, "entity", err.(*ValidationError).Field)
	})

	t.Run("unknown envelope field", func(t *testing.T) {
		raw := mutateRequest(t, func(root map[string]any, _ map[string]any) {
			root["unexpected"] = true
		})
		_, err := decodeRequest(t, raw)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown field")
	})

	t.Run("unknown fields field", func(t *testing.T) {
		raw := mutateRequest(t, func(_ map[string]any, fields map[string]any) {
			fields["unexpected"] = true
		})
		_, err := decodeRequest(t, raw)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown field")
	})

	t.Run("legacy payload rejected", func(t *testing.T) {
		legacy := `{"mti":"0100","pan":"4111111111111111","processing_code":"003000","transaction_amount":1234}`
		_, err := decodeRequest(t, legacy)
		require.Error(t, err)
	})
}

func TestInvalidFieldValues(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(root map[string]any, fields map[string]any)
		field  string
	}{
		{"mti format", func(_ map[string]any, f map[string]any) { f["mti"] = "100" }, "mti"},
		{"processing code format", func(_ map[string]any, f map[string]any) { f["processing_code"] = "0030" }, "processing_code"},
		{"currency format", func(_ map[string]any, f map[string]any) { f["currency"] = "98" }, "currency"},
		{"timestamp with timezone", func(_ map[string]any, f map[string]any) { f["transaction_timestamp"] = "2019-05-09T15:52:00Z" }, "transaction_timestamp"},
		{"timestamp invalid", func(_ map[string]any, f map[string]any) { f["transaction_timestamp"] = "09/05/2019" }, "transaction_timestamp"},
		{"card type enum", func(_ map[string]any, f map[string]any) { f["card_type"] = "OTHER" }, "card_type"},
		{"account type enum", func(_ map[string]any, f map[string]any) { f["account_type"] = "99" }, "account_type"},
		{"authorization code format", func(_ map[string]any, f map[string]any) { f["authorization_code"] = "ABC12" }, "authorization_code"},
		{"response code format", func(_ map[string]any, f map[string]any) { f["response_code"] = "0" }, "response_code"},
		{"original network data not object", func(_ map[string]any, f map[string]any) { f["original_network_data"] = "..." }, "original_network_data"},
		{"validation results not array", func(_ map[string]any, f map[string]any) { f["validation_results"] = map[string]any{} }, "validation_results"},
		{"validation results item not object", func(_ map[string]any, f map[string]any) { f["validation_results"] = []any{"x"} }, "validation_results"},
		{"empty street address", func(_ map[string]any, f map[string]any) { f["cardholder_street_address"] = " " }, "cardholder_street_address"},
		{"empty postal code", func(_ map[string]any, f map[string]any) { f["cardholder_postal_code"] = "" }, "cardholder_postal_code"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := mutateRequest(t, tt.mutate)
			req, err := decodeRequest(t, raw)
			require.NoError(t, err)
			err = req.Validate()
			require.Error(t, err)
			var validationErr *ValidationError
			require.ErrorAs(t, err, &validationErr)
			assert.Equal(t, tt.field, validationErr.Field)
		})
	}
}

func TestAmountMustBeJSONNumber(t *testing.T) {
	raw := mutateRequest(t, func(_ map[string]any, fields map[string]any) {
		fields["amount_settlement"] = "10.00"
	})
	_, err := decodeRequest(t, raw)
	require.Error(t, err)
}

func TestCardMetadataConditionalRules(t *testing.T) {
	t.Run("account_name_request Y valid", func(t *testing.T) {
		raw := mutateRequest(t, func(root map[string]any, _ map[string]any) {
			meta := root["card_metadata"].(map[string]any)
			meta["additional_service_request_data"] = map[string]any{"account_name_request": "Y"}
		})
		req, err := decodeRequest(t, raw)
		require.NoError(t, err)
		assert.NoError(t, req.Validate())
	})

	t.Run("account_name_request Y requires owner data", func(t *testing.T) {
		raw := mutateRequest(t, func(root map[string]any, _ map[string]any) {
			meta := root["card_metadata"].(map[string]any)
			meta["additional_service_request_data"] = map[string]any{"account_name_request": "Y"}
			delete(meta, "account_owner_data")
		})
		req, err := decodeRequest(t, raw)
		require.NoError(t, err)
		err = req.Validate()
		require.Error(t, err)
		assert.Equal(t, "account_owner_data", err.(*ValidationError).Field)
	})

	t.Run("account_name_request Y requires result decisions", func(t *testing.T) {
		raw := mutateRequest(t, func(root map[string]any, _ map[string]any) {
			meta := root["card_metadata"].(map[string]any)
			meta["additional_service_request_data"] = map[string]any{"account_name_request": "Y"}
			meta["account_owner_data"] = []any{map[string]any{"account_owner_type": "PRIMARY_OWNER"}}
		})
		req, err := decodeRequest(t, raw)
		require.NoError(t, err)
		err = req.Validate()
		require.Error(t, err)
		assert.Equal(t, "additional_service_result_data", err.(*ValidationError).Field)
	})

	t.Run("account_name_request Y missing match decision", func(t *testing.T) {
		raw := mutateRequest(t, func(root map[string]any, _ map[string]any) {
			meta := root["card_metadata"].(map[string]any)
			meta["additional_service_request_data"] = map[string]any{"account_name_request": "Y"}
			meta["account_owner_data"] = []any{map[string]any{"account_owner_type": "PRIMARY_OWNER"}}
			meta["additional_service_result_data"] = map[string]any{
				"full_name_account_match_decision":   "MATCH",
				"last_name_account_match_decision":   "MATCH",
				"middle_name_account_match_decision": "MATCH",
			}
		})
		req, err := decodeRequest(t, raw)
		require.NoError(t, err)
		err = req.Validate()
		require.Error(t, err)
		assert.Equal(t, "first_name_account_match_decision", err.(*ValidationError).Field)
	})

	t.Run("account_name_request Y invalid decision enum", func(t *testing.T) {
		raw := mutateRequest(t, func(root map[string]any, _ map[string]any) {
			meta := root["card_metadata"].(map[string]any)
			meta["additional_service_request_data"] = map[string]any{"account_name_request": "Y"}
			meta["account_owner_data"] = []any{map[string]any{"account_owner_type": "PRIMARY_OWNER"}}
			meta["additional_service_result_data"] = map[string]any{
				"full_name_account_match_decision":   "MAYBE",
				"last_name_account_match_decision":   "MATCH",
				"middle_name_account_match_decision": "MATCH",
				"first_name_account_match_decision":  "MATCH",
			}
		})
		req, err := decodeRequest(t, raw)
		require.NoError(t, err)
		err = req.Validate()
		require.Error(t, err)
		assert.Equal(t, "full_name_account_match_decision", err.(*ValidationError).Field)
	})

	t.Run("account_name_request I requires result", func(t *testing.T) {
		raw := mutateRequest(t, func(root map[string]any, _ map[string]any) {
			meta := root["card_metadata"].(map[string]any)
			meta["account_owner_data"] = []any{map[string]any{"account_owner_type": "PRIMARY_OWNER"}}
		})
		req, err := decodeRequest(t, raw)
		require.NoError(t, err)
		err = req.Validate()
		require.Error(t, err)
		assert.Equal(t, "account_name_request_result", err.(*ValidationError).Field)
	})

	t.Run("account_name_request invalid value", func(t *testing.T) {
		raw := mutateRequest(t, func(root map[string]any, _ map[string]any) {
			meta := root["card_metadata"].(map[string]any)
			meta["additional_service_request_data"] = map[string]any{"account_name_request": "X"}
		})
		req, err := decodeRequest(t, raw)
		require.NoError(t, err)
		err = req.Validate()
		require.Error(t, err)
		assert.Equal(t, "account_name_request", err.(*ValidationError).Field)
	})

	t.Run("card_metadata must be object", func(t *testing.T) {
		raw := mutateRequest(t, func(root map[string]any, _ map[string]any) {
			root["card_metadata"] = []any{"invalid"}
		})
		req, err := decodeRequest(t, raw)
		require.NoError(t, err)
		err = req.Validate()
		require.Error(t, err)
		assert.Equal(t, "card_metadata", err.(*ValidationError).Field)
	})
}

func TestFromDomainPreservesWireEnvelope(t *testing.T) {
	auth, err := DecodeAndValidate([]byte(samplePismoJSON))
	require.NoError(t, err)

	req := FromDomain(auth)
	raw, err := json.Marshal(req)
	require.NoError(t, err)

	var decoded map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &decoded))
	assert.Contains(t, decoded, "id")
	assert.Contains(t, decoded, "entity")
	assert.Contains(t, decoded, "fields")
	assert.Contains(t, decoded, "card_metadata")

	var fields map[string]any
	require.NoError(t, json.Unmarshal(decoded["fields"], &fields))
	assert.Equal(t, "00", fields["response_code"])
	assert.Equal(t, float64(10), fields["amount_transaction"])
	assert.Equal(t, "2019-05-09 15:52:00", fields["transaction_timestamp"])
	assert.Equal(t, "190425", fields["chip_transaction_date"])
	assert.Equal(t, "string", fields["chip_transaction_type"])
	assert.Equal(t, "0076", fields["chip_transaction_currency_code"])
	assert.Equal(t, "3900", fields["chip_application_transaction_counter"])
	assert.Equal(t, "00", fields["transaction_type"])
	assert.Equal(t, float64(12345), fields["cardholder_postal_code"])
	assert.Equal(t, "0", fields["network_score"])
	assert.False(t, strings.Contains(string(raw), "authorization_id"))
}

func TestDecodeAndValidateRejectsInvalidPayload(t *testing.T) {
	_, err := DecodeAndValidate([]byte(`not-json`))
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrValidation)

	raw := mutateRequest(t, func(_ map[string]any, fields map[string]any) {
		delete(fields, "mti")
	})
	_, err = DecodeAndValidate([]byte(raw))
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrValidation)
}
