package domain

import (
	"crypto/rand"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

const (
	// TotalAuthorizationTimeout is the fixed deadline for the whole
	// authorization request (validation, external calls, persistence, event
	// publication and response).
	TotalAuthorizationTimeout = 2 * time.Second

	// Response codes returned to the acquirer.
	ResponseCodeApproved            = "00"
	ResponseCodeDenied              = "05"
	ResponseCodeInsufficientBalance = "51"
	ResponseCodeInvalidPIN          = "55"
	ResponseCodeDuplicate           = "94"

	// MTI values with special business handling.
	MTIAuthorization = "0100"
	MTIReversal      = "0400"

	authorizationIDLength = 6
)

var (
	reMTI                   = regexp.MustCompile(`^[0-9]{4}$`)
	reProcessingCode        = regexp.MustCompile(`^[0-9]{6}$`)
	reSTAN                  = regexp.MustCompile(`^[0-9]{6}$`)
	reMCC                   = regexp.MustCompile(`^[0-9]{4}$`)
	rePOSEntryMode          = regexp.MustCompile(`^[0-9]{3}$`)
	reCardSequenceNumber    = regexp.MustCompile(`^[0-9]{3}$`)
	rePOSConditionCode      = regexp.MustCompile(`^[0-9]{2}$`)
	reRRN                   = regexp.MustCompile(`^[A-Za-z0-9]{12}$`)
	reCurrencyCode          = regexp.MustCompile(`^[0-9]{3}$`)
	authorizationIDAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
)

// AuthorizationInput holds the 20 fields received from the acquirer.
type AuthorizationInput struct {
	MTI                      string
	PAN                      string
	ProcessingCode           string
	TransactionAmount        int64
	TransmissionDateTime     string
	STAN                     string
	LocalTimeDate            string
	ExpirationDate           string
	MCC                      string
	POSEntryMode             string
	CardSequenceNumber       string
	POSConditionCode         string
	Track2Data               string
	RRN                      string
	TerminalID               string
	MerchantID               string
	CardAcceptorNameLocation string
	CurrencyCode             string
	PinData                  string
	ICCEMVSystemRelatedData  string
}

// Validate checks presence, type-independent format and size rules for all 20
// input fields, returning a *ValidationError for the first invalid field.
func (in AuthorizationInput) Validate() error {
	if !reMTI.MatchString(in.MTI) {
		return validationError("mti")
	}
	if n := utf8.RuneCountInString(in.PAN); n < 1 || n > 255 {
		return validationError("pan")
	}
	if !reProcessingCode.MatchString(in.ProcessingCode) {
		return validationError("processing_code")
	}
	if in.TransactionAmount <= 0 {
		return validationError("transaction_amount")
	}
	if !validTransmissionDateTime(in.TransmissionDateTime) {
		return validationError("transmission_date_time")
	}
	if !reSTAN.MatchString(in.STAN) {
		return validationError("stan")
	}
	if !validLocalTimeDate(in.LocalTimeDate) {
		return validationError("local_time_date")
	}
	if !validExpirationDate(in.ExpirationDate) {
		return validationError("expiration_date")
	}
	if !reMCC.MatchString(in.MCC) {
		return validationError("mcc")
	}
	if !rePOSEntryMode.MatchString(in.POSEntryMode) {
		return validationError("pos_entry_mode")
	}
	if !reCardSequenceNumber.MatchString(in.CardSequenceNumber) {
		return validationError("card_sequence_number")
	}
	if !rePOSConditionCode.MatchString(in.POSConditionCode) {
		return validationError("pos_condition_code")
	}
	if n := utf8.RuneCountInString(in.Track2Data); n < 1 || n > 255 {
		return validationError("track_2_data")
	}
	if !reRRN.MatchString(in.RRN) {
		return validationError("rrn")
	}
	if utf8.RuneCountInString(in.TerminalID) != 8 {
		return validationError("terminal_id")
	}
	if utf8.RuneCountInString(in.MerchantID) != 15 {
		return validationError("merchant_id")
	}
	if n := utf8.RuneCountInString(in.CardAcceptorNameLocation); n < 1 || n > 40 {
		return validationError("card_acceptor_name_location")
	}
	if !reCurrencyCode.MatchString(in.CurrencyCode) {
		return validationError("currency_code")
	}
	if n := utf8.RuneCountInString(in.PinData); n < 1 || n > 255 {
		return validationError("pin_data")
	}
	if n := utf8.RuneCountInString(in.ICCEMVSystemRelatedData); n < 1 || n > 4096 {
		return validationError("icc_emv_system_related_data")
	}
	return nil
}

// ToAuthorization converts a validated input into the domain entity.
func (in AuthorizationInput) ToAuthorization() Authorization {
	return Authorization{
		MTI:                      in.MTI,
		PAN:                      in.PAN,
		ProcessingCode:           in.ProcessingCode,
		TransactionAmount:        in.TransactionAmount,
		TransmissionDateTime:     in.TransmissionDateTime,
		STAN:                     in.STAN,
		LocalTimeDate:            in.LocalTimeDate,
		ExpirationDate:           in.ExpirationDate,
		MCC:                      in.MCC,
		POSEntryMode:             in.POSEntryMode,
		CardSequenceNumber:       in.CardSequenceNumber,
		POSConditionCode:         in.POSConditionCode,
		Track2Data:               in.Track2Data,
		RRN:                      in.RRN,
		TerminalID:               in.TerminalID,
		MerchantID:               in.MerchantID,
		CardAcceptorNameLocation: in.CardAcceptorNameLocation,
		CurrencyCode:             in.CurrencyCode,
		PinData:                  in.PinData,
		ICCEMVSystemRelatedData:  in.ICCEMVSystemRelatedData,
	}
}

// Authorization is an approved transaction authorization or reversal.
type Authorization struct {
	MTI                      string
	PAN                      string
	ProcessingCode           string
	TransactionAmount        int64
	TransmissionDateTime     string
	STAN                     string
	LocalTimeDate            string
	ExpirationDate           string
	MCC                      string
	POSEntryMode             string
	CardSequenceNumber       string
	POSConditionCode         string
	Track2Data               string
	RRN                      string
	TerminalID               string
	MerchantID               string
	CardAcceptorNameLocation string
	CurrencyCode             string
	PinData                  string
	ICCEMVSystemRelatedData  string
	AuthorizationIDResponse  string
	ResponseCode             string
	CreatedAt                time.Time
}

// DuplicateKey identifies an authorization for duplicate detection.
type DuplicateKey struct {
	RRN        string
	STAN       string
	TerminalID string
	MerchantID string
	MTI        string
}

// DuplicateKey returns the duplicate detection key for the authorization.
func (a Authorization) DuplicateKey() DuplicateKey {
	return DuplicateKey{
		RRN:        a.RRN,
		STAN:       a.STAN,
		TerminalID: a.TerminalID,
		MerchantID: a.MerchantID,
		MTI:        a.MTI,
	}
}

// OriginalKey returns the key used to locate the original authorization of a
// reversal (MTI 0100 with the same RRN, STAN, terminal and merchant).
func (a Authorization) OriginalKey() DuplicateKey {
	key := a.DuplicateKey()
	key.MTI = MTIAuthorization
	return key
}

// IsReversal reports whether the message is a reversal (MTI 0400).
func (a Authorization) IsReversal() bool {
	return a.MTI == MTIReversal
}

// AmountBRL converts the integer amount in cents to a decimal in reais.
func (a Authorization) AmountBRL() decimal.Decimal {
	return decimal.New(a.TransactionAmount, -2)
}

// AmountBRLString formats the amount in reais with two decimal places.
func (a Authorization) AmountBRLString() string {
	return a.AmountBRL().StringFixed(2)
}

// GenerateAuthorizationID returns a cryptographically random 6 character
// uppercase alphanumeric authorization identifier.
func GenerateAuthorizationID() (string, error) {
	maxByte := 256 - (256 % len(authorizationIDAlphabet))
	out := make([]byte, authorizationIDLength)
	buf := make([]byte, 1)
	for i := range out {
		for {
			if _, err := rand.Read(buf); err != nil {
				return "", err
			}
			if int(buf[0]) < maxByte {
				out[i] = authorizationIDAlphabet[int(buf[0])%len(authorizationIDAlphabet)]
				break
			}
		}
	}
	return string(out), nil
}

// MaskPAN keeps the first 6 and last 4 characters of the PAN, masking the
// middle. Short values are fully masked to avoid exposing the whole PAN.
func MaskPAN(pan string) string {
	if pan == "" {
		return ""
	}
	runes := []rune(pan)
	if len(runes) <= 10 {
		return strings.Repeat("*", len(runes))
	}
	return string(runes[:6]) + strings.Repeat("*", len(runes)-10) + string(runes[len(runes)-4:])
}

func validTransmissionDateTime(value string) bool {
	if len(value) != 10 || !allDigits(value) {
		return false
	}
	month, _ := twoDigits(value[0:2])
	day, _ := twoDigits(value[2:4])
	hour, _ := twoDigits(value[4:6])
	minute, _ := twoDigits(value[6:8])
	second, _ := twoDigits(value[8:10])
	return month >= 1 && month <= 12 &&
		day >= 1 && day <= 31 &&
		hour >= 0 && hour <= 23 &&
		minute >= 0 && minute <= 59 &&
		second >= 0 && second <= 59
}

func validLocalTimeDate(value string) bool {
	if len(value) != 10 || !allDigits(value) {
		return false
	}
	hour, _ := twoDigits(value[0:2])
	minute, _ := twoDigits(value[2:4])
	second, _ := twoDigits(value[4:6])
	month, _ := twoDigits(value[6:8])
	day, _ := twoDigits(value[8:10])
	return hour >= 0 && hour <= 23 &&
		minute >= 0 && minute <= 59 &&
		second >= 0 && second <= 59 &&
		month >= 1 && month <= 12 &&
		day >= 1 && day <= 31
}

func validExpirationDate(value string) bool {
	if len(value) != 4 || !allDigits(value) {
		return false
	}
	month, _ := twoDigits(value[2:4])
	return month >= 1 && month <= 12
}

func allDigits(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

func twoDigits(value string) (int, bool) {
	if len(value) != 2 {
		return 0, false
	}
	return int(value[0]-'0')*10 + int(value[1]-'0'), true
}
