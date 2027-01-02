package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/shopspring/decimal"
)

const (
	existsByAuthorizationIDQuery = `SELECT 1 FROM authorizations WHERE authorization_id = ? LIMIT 1`

	insertAuthorizationQuery = `INSERT INTO authorizations (
		authorization_id, entity,
		mti, card_id, account_id, amount_transaction, amount_local, amount_settlement,
		transaction_timestamp, processing_code, currency, payment_card_brand,
		merchant_id_code, merchant_name, merchant_city, merchant_state_or_country_code,
		merchant_terminal_id, atc_chip, atc_database, cvv_data, entry_mode, mcc,
		card_type, country_code, chip_validation, postal_code,
		chip_cryptogram_information_data, chip_transaction_date, chip_transaction_type,
		chip_amount_authorized, chip_transaction_currency_code,
		chip_application_interchange_profile, chip_terminal_country_code,
		chip_cardholder_verification_method, chip_terminal_capabilities, chip_amount_other,
		chip_application_transaction_counter, cardholder_postal_code, transaction_type,
		nsu, retrieval_reference_number, authorization_code, incoming_authorization_code,
		network_response_code, terminal_capability, tvr, cvr, number_of_installments,
		network_score, pos_postal_code, acquirer_code, denial_code, financial_network_code,
		banknet_reference_number, original_network_data, cvv_presence, password_present,
		account_type, validation_results, program_id, token_id, wallet_id,
		cardholder_street_number, cardholder_street_address, match_address,
		match_postal_code, no_address_data,
		card_metadata, account_owner_data, additional_service_result_data,
		additional_service_request_data,
		is_approved, response_code, merchant_denial_code, created_at
	) VALUES (
		?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
		?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
	)`

	mysqlDuplicateEntryError = 1062
)

// AuthorizationRepository implements ports.AuthorizationRepository on MySQL.
type AuthorizationRepository struct {
	db *sql.DB
}

var _ ports.AuthorizationRepository = (*AuthorizationRepository)(nil)

func NewAuthorizationRepository(db *sql.DB) *AuthorizationRepository {
	return &AuthorizationRepository{db: db}
}

func (r *AuthorizationRepository) ExistsByAuthorizationID(ctx context.Context, authorizationID string) (bool, error) {
	var one int
	err := r.db.QueryRowContext(
		ctx,
		existsByAuthorizationIDQuery,
		authorizationID,
	).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (r *AuthorizationRepository) RunInTransaction(ctx context.Context, fn func(tx ports.Transaction) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	if err := fn(&transaction{tx: tx}); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	committed = true
	return nil
}

type transaction struct {
	tx *sql.Tx
}

var _ ports.Transaction = (*transaction)(nil)

func (t *transaction) Insert(ctx context.Context, auth domain.Authorization) error {
	_, err := t.tx.ExecContext(
		ctx,
		insertAuthorizationQuery,
		auth.ID,
		auth.Entity,
		auth.MTI,
		nullableInt64(auth.CardID),
		nullableInt64(auth.AccountID),
		nullableDecimal(auth.Amount),
		nullableDecimal(auth.AmountLocal),
		nullableDecimal(auth.AmountSettlement),
		auth.Timestamp,
		auth.ProcessingCode,
		auth.Currency,
		nullableString(auth.PaymentCardBrand),
		nullableString(auth.MerchantIDCode),
		nullableString(auth.MerchantName),
		nullableString(auth.MerchantCity),
		nullableString(auth.MerchantStateOrCountryCode),
		nullableString(auth.MerchantTerminalID),
		nullableString(auth.ATChip),
		nullableString(auth.ATDatabase),
		nullableString(auth.CVVData),
		nullableString(auth.EntryMode),
		nullableString(auth.MCC),
		nullableString(auth.CardType),
		nullableString(auth.CountryCode),
		nullableBool(auth.ChipValidation),
		nullableString(auth.PostalCode),
		nullableString(auth.ChipCryptogramInformationData),
		nullableString(auth.ChipDate),
		nullableString(auth.ChipType),
		nullableString(auth.ChipAmountAuthorized),
		nullableString(auth.ChipCurrencyCode),
		nullableString(auth.ChipApplicationInterchangeProfile),
		nullableString(auth.ChipTerminalCountryCode),
		nullableString(auth.ChipCardholderVerificationMethod),
		nullableString(auth.ChipTerminalCapabilities),
		nullableString(auth.ChipAmountOther),
		nullableString(auth.ChipApplicationCounter),
		nullableScalar(auth.CardholderPostalCode),
		nullableString(auth.Type),
		nullableString(auth.NSU),
		nullableString(auth.RetrievalReferenceNumber),
		auth.AuthorizationCode,
		nullableString(auth.IncomingAuthorizationCode),
		auth.ResponseCode,
		nullableString(auth.TerminalCapability),
		nullableString(auth.TVR),
		nullableString(auth.CVR),
		nullableInt64(auth.NumberOfInstallments),
		nullableScalar(auth.NetworkScore),
		nullableString(auth.POSPostalCode),
		nullableString(auth.AcquirerCode),
		nullableString(auth.DenialCode),
		nullableString(auth.FinancialNetworkCode),
		nullableString(auth.BanknetReferenceNumber),
		jsonObjectOrDefault(auth.OriginalNetworkData),
		nullableBool(auth.CVVPresence),
		nullableBool(auth.PasswordPresent),
		nullableString(auth.AccountType),
		nullableJSONValue(auth.ValidationResults),
		nullableInt64(auth.ProgramID),
		nullableInt64(auth.TokenID),
		nullableString(auth.WalletID),
		nullableScalar(auth.CardholderStreetNumber),
		auth.CardholderStreetAddress,
		nullableBool(auth.MatchAddress),
		nullableBool(auth.MatchPostalCode),
		nullableBool(auth.NoAddressData),
		nullableJSONValue(auth.CardMetadata),
		cardMetadataBlock(auth.CardMetadata, "account_owner_data"),
		cardMetadataBlock(auth.CardMetadata, "additional_service_result_data"),
		cardMetadataBlock(auth.CardMetadata, "additional_service_request_data"),
		auth.Decision.IsApproved,
		auth.Decision.ResponseCode,
		nullableDecisionCode(auth.Decision.MerchantDenialCode),
		auth.CreatedAt.UTC(),
	)
	if err != nil {
		var mysqlErr *mysqlDriver.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == mysqlDuplicateEntryError {
			return domain.ErrDuplicate
		}
		return err
	}
	return nil
}

func nullableString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableInt64(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableBool(value *bool) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableDecimal(value *decimal.Decimal) any {
	if value == nil {
		return nil
	}
	return value.StringFixed(2)
}

func nullableScalar(value *domain.Scalar) any {
	if value == nil {
		return nil
	}
	return value.String()
}

func nullableDecisionCode(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func nullableJSONValue(value any) any {
	if value == nil {
		return nil
	}
	switch typed := value.(type) {
	case []map[string]any:
		if typed == nil {
			return nil
		}
	case map[string]any:
		if typed == nil {
			return nil
		}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return string(raw)
}

func jsonObjectOrDefault(value map[string]any) any {
	if value == nil {
		return "{}"
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func cardMetadataBlock(meta map[string]any, key string) any {
	if meta == nil {
		return nil
	}
	value, ok := meta[key]
	if !ok || value == nil {
		return nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return string(raw)
}
