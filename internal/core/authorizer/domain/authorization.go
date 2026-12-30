package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

const (
	// TotalAuthorizationTimeout is the fixed deadline for the whole
	// authorization request (validation, external calls, persistence, event
	// publication and response).
	TotalAuthorizationTimeout = 2 * time.Second

	EntityTransaction = "transaction"

	// Business response codes returned to Pismo.
	ResponseCodeApproved            = "00"
	ResponseCodeDenied              = "05"
	ResponseCodeInsufficientBalance = "51"
	ResponseCodeDuplicate           = "94"

	// Merchant denial codes.
	MerchantDenialCodeCannotApproveNow = "02"
	MerchantDenialCodeDoNotTryAgain    = "03"
)

var (
	reMTI               = regexp.MustCompile(`^[0-9]{4}$`)
	reProcessingCode    = regexp.MustCompile(`^[0-9]{6}$`)
	reCurrency          = regexp.MustCompile(`^[0-9]{3}$`)
	reAuthorizationCode = regexp.MustCompile(`^[A-Za-z0-9]{6}$`)
	reResponseCode      = regexp.MustCompile(`^[0-9]{2}$`)
)

// Decimal is a JSON number backed by shopspring/decimal. It marshals back as a
// JSON number (not a quoted string) so the Pismo envelope is preserved when
// forwarded to integrations and published to SNS.
type Decimal struct {
	decimal.Decimal
}

func (d *Decimal) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return fmt.Errorf("amount must be a number")
	}
	if trimmed[0] == '"' {
		return fmt.Errorf("amount must be a number")
	}
	value, err := decimal.NewFromString(string(trimmed))
	if err != nil {
		return err
	}
	d.Decimal = value
	return nil
}

func (d Decimal) MarshalJSON() ([]byte, error) {
	return []byte(d.Decimal.String()), nil
}

// FlexibleDecimal accepts either a JSON number or a numeric string (Pismo's
// sample sends network_score as "0" even though the documented type is number).
type FlexibleDecimal struct {
	decimal.Decimal
	raw json.RawMessage
	set bool
}

func (d *FlexibleDecimal) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return fmt.Errorf("number must not be null")
	}
	raw := string(trimmed)
	if trimmed[0] == '"' {
		var value string
		if err := json.Unmarshal(trimmed, &value); err != nil {
			return err
		}
		raw = value
	}
	value, err := decimal.NewFromString(raw)
	if err != nil {
		return err
	}
	d.Decimal = value
	d.raw = append(json.RawMessage(nil), trimmed...)
	d.set = true
	return nil
}

func (d FlexibleDecimal) MarshalJSON() ([]byte, error) {
	if d.set && len(d.raw) > 0 {
		return d.raw, nil
	}
	return []byte(d.Decimal.String()), nil
}

// FlexibleString accepts either a JSON string or a JSON number, as documented
// for cardholder_postal_code and cardholder_street_number in the Pismo sample.
type FlexibleString struct {
	value string
	raw   json.RawMessage
	set   bool
}

// NewFlexibleString builds a FlexibleString value for programmatic use.
func NewFlexibleString(value string) FlexibleString {
	raw, _ := json.Marshal(value)
	return FlexibleString{value: value, raw: raw, set: true}
}

func (f *FlexibleString) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return fmt.Errorf("value must be a string or number")
	}
	if trimmed[0] == '"' {
		var value string
		if err := json.Unmarshal(trimmed, &value); err != nil {
			return err
		}
		f.value = value
		f.raw = append(json.RawMessage(nil), trimmed...)
		f.set = true
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return err
	}
	if _, ok := value.(json.Number); !ok {
		return fmt.Errorf("value must be a string or number")
	}
	f.value = string(trimmed)
	f.raw = append(json.RawMessage(nil), trimmed...)
	f.set = true
	return nil
}

func (f FlexibleString) MarshalJSON() ([]byte, error) {
	if !f.set {
		return []byte("null"), nil
	}
	if len(f.raw) > 0 {
		return f.raw, nil
	}
	return json.Marshal(f.value)
}

func (f FlexibleString) String() string { return f.value }
func (f FlexibleString) IsSet() bool    { return f.set }

// PismoRequest is the Zero Balance webhook envelope sent by Pismo.
type PismoRequest struct {
	ID           string          `json:"id"`
	Entity       string          `json:"entity"`
	Fields       PismoFields     `json:"fields"`
	CardMetadata json.RawMessage `json:"card_metadata,omitempty"`
}

func (r *PismoRequest) UnmarshalJSON(data []byte) error {
	type alias PismoRequest
	var aux alias
	if err := decodeStrict(data, &aux); err != nil {
		return err
	}
	*r = PismoRequest(aux)
	return nil
}

// PismoFields contains the 65 fields documented for the Zero Balance webhook.
type PismoFields struct {
	MTI                               string           `json:"mti,omitempty"`
	CardID                            *int64           `json:"card_id,omitempty"`
	AccountID                         *int64           `json:"account_id,omitempty"`
	AmountTransaction                 *Decimal         `json:"amount_transaction,omitempty"`
	AmountLocal                       *Decimal         `json:"amount_local,omitempty"`
	AmountSettlement                  *Decimal         `json:"amount_settlement,omitempty"`
	TransactionTimestamp              string           `json:"transaction_timestamp,omitempty"`
	ProcessingCode                    string           `json:"processing_code,omitempty"`
	Currency                          string           `json:"currency,omitempty"`
	PaymentCardBrand                  *string          `json:"payment_card_brand,omitempty"`
	MerchantIDCode                    *string          `json:"merchant_id_code,omitempty"`
	MerchantName                      *string          `json:"merchant_name,omitempty"`
	MerchantCity                      *string          `json:"merchant_city,omitempty"`
	MerchantStateOrCountryCode        *string          `json:"merchant_state_or_country_code,omitempty"`
	MerchantTerminalID                *string          `json:"merchant_terminal_id,omitempty"`
	ATChip                            *string          `json:"atc_chip,omitempty"`
	ATDatabase                        *string          `json:"atc_database,omitempty"`
	CVVData                           *string          `json:"cvv_data,omitempty"`
	EntryMode                         *string          `json:"entry_mode,omitempty"`
	MCC                               *string          `json:"mcc,omitempty"`
	CardType                          *string          `json:"card_type,omitempty"`
	CountryCode                       *string          `json:"country_code,omitempty"`
	ChipValidation                    *bool            `json:"chip_validation,omitempty"`
	PostalCode                        *string          `json:"postal_code,omitempty"`
	ChipCryptogramInformationData     *string          `json:"chip_cryptogram_information_data,omitempty"`
	ChipTransactionDate               *string          `json:"chip_transaction_date,omitempty"`
	ChipTransactionType               *string          `json:"chip_transaction_type,omitempty"`
	ChipAmountAuthorized              *string          `json:"chip_amount_authorized,omitempty"`
	ChipTransactionCurrencyCode       *string          `json:"chip_transaction_currency_code,omitempty"`
	ChipApplicationInterchangeProfile *string          `json:"chip_application_interchange_profile,omitempty"`
	ChipTerminalCountryCode           *string          `json:"chip_terminal_country_code,omitempty"`
	ChipCardholderVerificationMethod  *string          `json:"chip_cardholder_verification_method,omitempty"`
	ChipTerminalCapabilities          *string          `json:"chip_terminal_capabilities,omitempty"`
	ChipAmountOther                   *string          `json:"chip_amount_other,omitempty"`
	ChipApplicationTransactionCounter *string          `json:"chip_application_transaction_counter,omitempty"`
	CardholderPostalCode              *FlexibleString  `json:"cardholder_postal_code,omitempty"`
	TransactionType                   *string          `json:"transaction_type,omitempty"`
	NSU                               *string          `json:"nsu,omitempty"`
	RetrievalReferenceNumber          *string          `json:"retrieval_reference_number,omitempty"`
	AuthorizationCode                 string           `json:"authorization_code,omitempty"`
	IncomingAuthorizationCode         *string          `json:"incoming_authorization_code,omitempty"`
	ResponseCode                      string           `json:"response_code,omitempty"`
	TerminalCapability                *string          `json:"terminal_capability,omitempty"`
	TVR                               *string          `json:"tvr,omitempty"`
	CVR                               *string          `json:"cvr,omitempty"`
	NumberOfInstallments              *int64           `json:"number_of_installments,omitempty"`
	NetworkScore                      *FlexibleDecimal `json:"network_score,omitempty"`
	POSPostalCode                     *string          `json:"pos_postal_code,omitempty"`
	AcquirerCode                      *string          `json:"acquirer_code,omitempty"`
	DenialCode                        *string          `json:"denial_code,omitempty"`
	FinancialNetworkCode              *string          `json:"financial_network_code,omitempty"`
	BanknetReferenceNumber            *string          `json:"banknet_reference_number,omitempty"`
	OriginalNetworkData               json.RawMessage  `json:"original_network_data,omitempty"`
	CVVPresence                       *bool            `json:"cvv_presence,omitempty"`
	PasswordPresent                   *bool            `json:"password_present,omitempty"`
	AccountType                       *string          `json:"account_type,omitempty"`
	ValidationResults                 json.RawMessage  `json:"validation_results,omitempty"`
	ProgramID                         *int64           `json:"program_id,omitempty"`
	TokenID                           *int64           `json:"token_id,omitempty"`
	WalletID                          *string          `json:"wallet_id,omitempty"`
	CardholderStreetNumber            *FlexibleString  `json:"cardholder_street_number,omitempty"`
	CardholderStreetAddress           string           `json:"cardholder_street_address,omitempty"`
	MatchAddress                      *bool            `json:"match_address,omitempty"`
	MatchPostalCode                   *bool            `json:"match_postal_code,omitempty"`
	NoAddressData                     *bool            `json:"no_address_data,omitempty"`
}

func (f *PismoFields) UnmarshalJSON(data []byte) error {
	type alias PismoFields
	var aux alias
	if err := decodeStrict(data, &aux); err != nil {
		return err
	}
	*f = PismoFields(aux)
	return nil
}

// CardMetadataBlocks holds the known conditional JSON blocks inside
// card_metadata, ready to be persisted in their own JSON columns.
type CardMetadataBlocks struct {
	AccountOwnerData             json.RawMessage
	AdditionalServiceResultData  json.RawMessage
	AdditionalServiceRequestData json.RawMessage
}

// Decision is the essential business response returned to Pismo and persisted
// in the authorizations table.
type Decision struct {
	IsApproved         bool
	ResponseCode       string
	MerchantDenialCode string
}

func ApprovedDecision() Decision {
	return Decision{IsApproved: true, ResponseCode: ResponseCodeApproved}
}

func FraudDeniedDecision() Decision {
	return Decision{
		IsApproved:         false,
		ResponseCode:       ResponseCodeDenied,
		MerchantDenialCode: MerchantDenialCodeDoNotTryAgain,
	}
}

func InsufficientBalanceDecision() Decision {
	return Decision{
		IsApproved:         false,
		ResponseCode:       ResponseCodeInsufficientBalance,
		MerchantDenialCode: MerchantDenialCodeCannotApproveNow,
	}
}

func DuplicateDecision() Decision {
	return Decision{
		IsApproved:         false,
		ResponseCode:       ResponseCodeDuplicate,
		MerchantDenialCode: MerchantDenialCodeDoNotTryAgain,
	}
}

// Authorization is the persisted business decision for a Pismo request.
type Authorization struct {
	Request   PismoRequest
	Decision  Decision
	CreatedAt time.Time
}

// AuthorizationID returns the Pismo transaction id used as the unique key.
func (a Authorization) AuthorizationID() string {
	return a.Request.ID
}

// Validate checks the envelope, all 65 fields and the known conditional blocks
// of card_metadata.
func (r PismoRequest) Validate() error {
	if strings.TrimSpace(r.ID) == "" {
		return validationError("id")
	}
	if r.Entity != EntityTransaction {
		return validationError("entity")
	}
	if err := r.Fields.Validate(); err != nil {
		return err
	}
	return validateCardMetadata(r.CardMetadata)
}

// Validate checks presence, types and formats of the 65 Pismo fields.
func (f PismoFields) Validate() error {
	if !reMTI.MatchString(f.MTI) {
		return validationError("mti")
	}
	if f.CardID == nil {
		return validationError("card_id")
	}
	if f.AccountID == nil {
		return validationError("account_id")
	}
	if f.AmountLocal == nil {
		return validationError("amount_local")
	}
	if f.AmountSettlement == nil {
		return validationError("amount_settlement")
	}
	if !validTransactionTimestamp(f.TransactionTimestamp) {
		return validationError("transaction_timestamp")
	}
	if !validProcessingCode(f.ProcessingCode) {
		return validationError("processing_code")
	}
	if !reCurrency.MatchString(f.Currency) {
		return validationError("currency")
	}
	if f.CardType != nil && !isOneOf(*f.CardType, "PLASTIC", "VIRTUAL", "TEMPORARY", "RECURRING") {
		return validationError("card_type")
	}
	if !validFlexibleString(f.CardholderPostalCode) {
		return validationError("cardholder_postal_code")
	}
	if !reAuthorizationCode.MatchString(f.AuthorizationCode) {
		return validationError("authorization_code")
	}
	if !reResponseCode.MatchString(f.ResponseCode) {
		return validationError("response_code")
	}
	if !validJSONObject(f.OriginalNetworkData) {
		return validationError("original_network_data")
	}
	if f.AccountType != nil && !isOneOf(*f.AccountType, "00", "10", "20", "30") {
		return validationError("account_type")
	}
	if !validJSONArrayOfObjects(f.ValidationResults) {
		return validationError("validation_results")
	}
	if !validFlexibleString(f.CardholderStreetNumber) {
		return validationError("cardholder_street_number")
	}
	if strings.TrimSpace(f.CardholderStreetAddress) == "" {
		return validationError("cardholder_street_address")
	}
	return nil
}

// AccountIDString returns the Pismo account id stringified for balances-api.
func (f PismoFields) AccountIDString() string {
	if f.AccountID == nil {
		return ""
	}
	return fmt.Sprintf("%d", *f.AccountID)
}

// AmountSettlementFixed formats amount_settlement with two decimal places.
func (f PismoFields) AmountSettlementFixed() string {
	if f.AmountSettlement == nil {
		return ""
	}
	return f.AmountSettlement.Decimal.StringFixed(2)
}

// TransactionTimestampTime parses the local timestamp accepted by validation.
func (f PismoFields) TransactionTimestampTime() (time.Time, error) {
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, f.TransactionTimestamp); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid transaction_timestamp")
}

// CardMetadataBlocks extracts the known conditional blocks from card_metadata.
func (r PismoRequest) CardMetadataBlocks() CardMetadataBlocks {
	var blocks CardMetadataBlocks
	if !isJSONObject(r.CardMetadata) {
		return blocks
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(r.CardMetadata, &root); err != nil {
		return blocks
	}
	blocks.AccountOwnerData = nonNullRaw(root["account_owner_data"])
	blocks.AdditionalServiceResultData = nonNullRaw(root["additional_service_result_data"])
	blocks.AdditionalServiceRequestData = nonNullRaw(root["additional_service_request_data"])
	return blocks
}

func validateCardMetadata(raw json.RawMessage) error {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil
	}
	if !isJSONObject(raw) {
		return validationError("card_metadata")
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return validationError("card_metadata")
	}

	accountNameRequest := ""
	if reqRaw, ok := root["additional_service_request_data"]; ok && !isJSONNull(reqRaw) {
		if !isJSONObject(reqRaw) {
			return validationError("additional_service_request_data")
		}
		var req map[string]json.RawMessage
		if err := json.Unmarshal(reqRaw, &req); err != nil {
			return validationError("additional_service_request_data")
		}
		requestRaw, ok := req["account_name_request"]
		if !ok || isJSONNull(requestRaw) {
			return validationError("account_name_request")
		}
		var value string
		if err := json.Unmarshal(requestRaw, &value); err != nil || (value != "I" && value != "Y") {
			return validationError("account_name_request")
		}
		accountNameRequest = value
	}

	owners, ownerCount, err := parseAccountOwnerData(root["account_owner_data"])
	if err != nil {
		return validationError("account_owner_data")
	}

	resultObjects := make([]map[string]json.RawMessage, 0)
	if resultRaw, ok := root["additional_service_result_data"]; ok && !isJSONNull(resultRaw) {
		resultMap, err := parseJSONObject(resultRaw)
		if err != nil {
			return validationError("additional_service_result_data")
		}
		resultObjects = append(resultObjects, resultMap)
	}
	for _, owner := range owners {
		if resultRaw, ok := owner["additional_service_result_data"]; ok && !isJSONNull(resultRaw) {
			resultMap, err := parseJSONObject(resultRaw)
			if err != nil {
				return validationError("additional_service_result_data")
			}
			resultObjects = append(resultObjects, resultMap)
		}
	}

	// Validate enums whenever the known fields are present.
	for _, result := range resultObjects {
		if err := validateResultEnums(result); err != nil {
			return err
		}
	}

	switch accountNameRequest {
	case "Y":
		if ownerCount == 0 {
			return validationError("account_owner_data")
		}
		if len(resultObjects) == 0 {
			return validationError("additional_service_result_data")
		}
		required := []string{
			"full_name_account_match_decision",
			"last_name_account_match_decision",
			"middle_name_account_match_decision",
			"first_name_account_match_decision",
		}
		for _, field := range required {
			value, found := findResultField(resultObjects, field)
			if !found {
				return validationError(field)
			}
			if !isOneOf(value, "MATCH", "PARTIAL_MATCH", "NO_MATCH", "UNVERIFIED") {
				return validationError(field)
			}
		}
	case "I":
		value, found := findResultField(resultObjects, "account_name_request_result")
		if !found {
			return validationError("account_name_request_result")
		}
		if !isOneOf(value, "NAME_MATCH_PERFORMED", "NAME_MATCH_NOT_PERFORMED", "NAME_MATCH_NOT_SUPPORTED") {
			return validationError("account_name_request_result")
		}
	}

	return nil
}

func decodeStrict(data []byte, out any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("trailing data after JSON value")
	}
	return nil
}

func parseAccountOwnerData(raw json.RawMessage) ([]map[string]json.RawMessage, int, error) {
	if len(raw) == 0 || isJSONNull(raw) {
		return nil, 0, nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' || !json.Valid(trimmed) {
		return nil, 0, fmt.Errorf("account_owner_data must be an array")
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil, 0, err
	}
	owners := make([]map[string]json.RawMessage, 0, len(items))
	for _, item := range items {
		owner, err := parseJSONObject(item)
		if err != nil {
			return nil, 0, err
		}
		owners = append(owners, owner)
	}
	return owners, len(items), nil
}

func parseJSONObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	if !isJSONObject(raw) {
		return nil, fmt.Errorf("value must be a JSON object")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	return obj, nil
}

func validateResultEnums(result map[string]json.RawMessage) error {
	decisions := []string{
		"full_name_account_match_decision",
		"last_name_account_match_decision",
		"middle_name_account_match_decision",
		"first_name_account_match_decision",
	}
	for _, field := range decisions {
		raw, ok := result[field]
		if !ok || isJSONNull(raw) {
			continue
		}
		var value string
		if err := json.Unmarshal(raw, &value); err != nil || !isOneOf(value, "MATCH", "PARTIAL_MATCH", "NO_MATCH", "UNVERIFIED") {
			return validationError(field)
		}
	}
	if raw, ok := result["account_name_request_result"]; ok && !isJSONNull(raw) {
		var value string
		if err := json.Unmarshal(raw, &value); err != nil || !isOneOf(value, "NAME_MATCH_PERFORMED", "NAME_MATCH_NOT_PERFORMED", "NAME_MATCH_NOT_SUPPORTED") {
			return validationError("account_name_request_result")
		}
	}
	return nil
}

func findResultField(results []map[string]json.RawMessage, field string) (string, bool) {
	for _, result := range results {
		raw, ok := result[field]
		if !ok || isJSONNull(raw) {
			continue
		}
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", true
		}
		return value, true
	}
	return "", false
}

func validTransactionTimestamp(value string) bool {
	if value == "" {
		return false
	}
	if _, err := time.Parse("2006-01-02T15:04:05", value); err == nil {
		return true
	}
	if _, err := time.Parse("2006-01-02 15:04:05", value); err == nil {
		return true
	}
	return false
}

func validProcessingCode(value string) bool {
	return value == "00" || reProcessingCode.MatchString(value)
}

func validFlexibleString(value *FlexibleString) bool {
	return value != nil && value.IsSet() && strings.TrimSpace(value.String()) != ""
}

func validJSONObject(raw json.RawMessage) bool {
	if !isJSONObject(raw) {
		return false
	}
	return json.Valid(raw)
}

func validJSONArrayOfObjects(raw json.RawMessage) bool {
	if len(raw) == 0 || isJSONNull(raw) {
		return true
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' || !json.Valid(trimmed) {
		return false
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return false
	}
	for _, item := range items {
		if !isJSONObject(item) {
			return false
		}
	}
	return true
}

func isJSONObject(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(trimmed)
}

func isJSONNull(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

func nonNullRaw(raw json.RawMessage) json.RawMessage {
	if isJSONNull(raw) {
		return nil
	}
	return raw
}

func isOneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}
