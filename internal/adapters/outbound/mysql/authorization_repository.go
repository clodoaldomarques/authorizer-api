package mysql

import (
	"bytes"
	"context"
	"database/sql"
	"errors"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	mysqlDriver "github.com/go-sql-driver/mysql"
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
	req := auth.Request
	f := req.Fields
	blocks := req.CardMetadataBlocks()

	timestamp, err := f.TransactionTimestampTime()
	if err != nil {
		return err
	}

	_, err = t.tx.ExecContext(
		ctx,
		insertAuthorizationQuery,
		req.ID,
		req.Entity,
		f.MTI,
		nullableInt64(f.CardID),
		nullableInt64(f.AccountID),
		nullableDecimal(f.AmountTransaction),
		nullableDecimal(f.AmountLocal),
		nullableDecimal(f.AmountSettlement),
		timestamp,
		f.ProcessingCode,
		f.Currency,
		nullableString(f.PaymentCardBrand),
		nullableString(f.MerchantIDCode),
		nullableString(f.MerchantName),
		nullableString(f.MerchantCity),
		nullableString(f.MerchantStateOrCountryCode),
		nullableString(f.MerchantTerminalID),
		nullableString(f.ATChip),
		nullableString(f.ATDatabase),
		nullableString(f.CVVData),
		nullableString(f.EntryMode),
		nullableString(f.MCC),
		nullableString(f.CardType),
		nullableString(f.CountryCode),
		nullableBool(f.ChipValidation),
		nullableString(f.PostalCode),
		nullableString(f.ChipCryptogramInformationData),
		nullableString(f.ChipTransactionDate),
		nullableString(f.ChipTransactionType),
		nullableString(f.ChipAmountAuthorized),
		nullableString(f.ChipTransactionCurrencyCode),
		nullableString(f.ChipApplicationInterchangeProfile),
		nullableString(f.ChipTerminalCountryCode),
		nullableString(f.ChipCardholderVerificationMethod),
		nullableString(f.ChipTerminalCapabilities),
		nullableString(f.ChipAmountOther),
		nullableString(f.ChipApplicationTransactionCounter),
		nullableFlexibleString(f.CardholderPostalCode),
		nullableString(f.TransactionType),
		nullableString(f.NSU),
		nullableString(f.RetrievalReferenceNumber),
		f.AuthorizationCode,
		nullableString(f.IncomingAuthorizationCode),
		f.ResponseCode,
		nullableString(f.TerminalCapability),
		nullableString(f.TVR),
		nullableString(f.CVR),
		nullableInt64(f.NumberOfInstallments),
		nullableFlexibleDecimal(f.NetworkScore),
		nullableString(f.POSPostalCode),
		nullableString(f.AcquirerCode),
		nullableString(f.DenialCode),
		nullableString(f.FinancialNetworkCode),
		nullableString(f.BanknetReferenceNumber),
		jsonValue(f.OriginalNetworkData),
		nullableBool(f.CVVPresence),
		nullableBool(f.PasswordPresent),
		nullableString(f.AccountType),
		nullableJSON(f.ValidationResults),
		nullableInt64(f.ProgramID),
		nullableInt64(f.TokenID),
		nullableString(f.WalletID),
		nullableFlexibleString(f.CardholderStreetNumber),
		f.CardholderStreetAddress,
		nullableBool(f.MatchAddress),
		nullableBool(f.MatchPostalCode),
		nullableBool(f.NoAddressData),
		nullableJSON(req.CardMetadata),
		nullableJSON(blocks.AccountOwnerData),
		nullableJSON(blocks.AdditionalServiceResultData),
		nullableJSON(blocks.AdditionalServiceRequestData),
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

func nullableDecimal(value *domain.Decimal) any {
	if value == nil {
		return nil
	}
	return value.Decimal.StringFixed(2)
}

func nullableFlexibleDecimal(value *domain.FlexibleDecimal) any {
	if value == nil {
		return nil
	}
	return value.Decimal.String()
}

func nullableFlexibleString(value *domain.FlexibleString) any {
	if value == nil || !value.IsSet() {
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

func nullableJSON(raw []byte) any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	return string(trimmed)
}

func jsonValue(raw []byte) any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "{}"
	}
	return string(trimmed)
}
