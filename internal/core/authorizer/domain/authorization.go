package domain

import (
	"time"

	"github.com/shopspring/decimal"
)

const (
	// TotalAuthorizationTimeout is the fixed deadline for the whole
	// authorization request (validation, external calls, persistence, event
	// publication and response).
	TotalAuthorizationTimeout = 2 * time.Second

	// Business response codes returned to the acquirer/network.
	ResponseCodeApproved             = "00"
	ResponseCodeDenied               = "05"
	ResponseCodeInsufficientBalance  = "51"
	ResponseCodeAuthenticationDenied = "55"
	ResponseCodeDuplicate            = "94"

	// Merchant denial codes.
	MerchantDenialCodeCannotApproveNow = "02"
	MerchantDenialCodeDoNotTryAgain    = "03"
)

// Scalar is a domain value that may be represented as text or as a number in
// external contracts, while keeping the original kind for serialization.
type Scalar struct {
	value   string
	numeric bool
}

func NewScalar(value string, numeric bool) Scalar {
	return Scalar{value: value, numeric: numeric}
}

func (s Scalar) String() string  { return s.value }
func (s Scalar) IsNumeric() bool { return s.numeric }

// Authorization is the canonical business representation of an authorization
// request and its decision. It is independent from any processor wire format or
// transport.
type Authorization struct {
	ID                                string
	Entity                            string
	MTI                               string
	CardID                            *int64
	AccountID                         *int64
	Amount                            *decimal.Decimal
	AmountLocal                       *decimal.Decimal
	AmountSettlement                  *decimal.Decimal
	Timestamp                         time.Time
	ProcessingCode                    string
	Currency                          string
	PaymentCardBrand                  *string
	MerchantIDCode                    *string
	MerchantName                      *string
	MerchantCity                      *string
	MerchantStateOrCountryCode        *string
	MerchantTerminalID                *string
	ATChip                            *string
	ATDatabase                        *string
	CVVData                           *string
	EntryMode                         *string
	MCC                               *string
	CardType                          *string
	CountryCode                       *string
	ChipValidation                    *bool
	PostalCode                        *string
	ChipCryptogramInformationData     *string
	ChipDate                          *string
	ChipType                          *string
	ChipAmountAuthorized              *string
	ChipCurrencyCode                  *string
	ChipApplicationInterchangeProfile *string
	ChipTerminalCountryCode           *string
	ChipCardholderVerificationMethod  *string
	ChipTerminalCapabilities          *string
	ChipAmountOther                   *string
	ChipApplicationCounter            *string
	CardholderPostalCode              *Scalar
	Type                              *string
	NSU                               *string
	RetrievalReferenceNumber          *string
	AuthorizationCode                 string
	IncomingAuthorizationCode         *string
	ResponseCode                      string
	TerminalCapability                *string
	TVR                               *string
	CVR                               *string
	NumberOfInstallments              *int64
	NetworkScore                      *Scalar
	POSPostalCode                     *string
	AcquirerCode                      *string
	DenialCode                        *string
	FinancialNetworkCode              *string
	BanknetReferenceNumber            *string
	OriginalNetworkData               map[string]any
	CVVPresence                       *bool
	PasswordPresent                   *bool
	AccountType                       *string
	ValidationResults                 []map[string]any
	ProgramID                         *int64
	TokenID                           *int64
	WalletID                          *string
	CardholderStreetNumber            *Scalar
	CardholderStreetAddress           string
	MatchAddress                      *bool
	MatchPostalCode                   *bool
	NoAddressData                     *bool
	CardMetadata                      map[string]any
	Decision                          Decision
	CreatedAt                         time.Time
}

// Decision is the essential business response returned to the acquirer and
// persisted in the authorizations table.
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

func AuthenticationDeniedDecision() Decision {
	return Decision{
		IsApproved:         false,
		ResponseCode:       ResponseCodeAuthenticationDenied,
		MerchantDenialCode: MerchantDenialCodeDoNotTryAgain,
	}
}

func DuplicateDecision() Decision {
	return Decision{
		IsApproved:         false,
		ResponseCode:       ResponseCodeDuplicate,
		MerchantDenialCode: MerchantDenialCodeDoNotTryAgain,
	}
}

// AuthorizationID returns the unique authorization identifier used for
// duplicate detection.
func (a Authorization) AuthorizationID() string {
	return a.ID
}
