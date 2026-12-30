package mysql

import (
	"context"
	"database/sql"
	"errors"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	mysqlDriver "github.com/go-sql-driver/mysql"
)

const (
	existsByDuplicateKeyQuery = `SELECT 1 FROM authorizations WHERE rrn = ? AND stan = ? AND terminal_id = ? AND merchant_id = ? AND mti = ? LIMIT 1`

	insertAuthorizationQuery = `INSERT INTO authorizations (
		mti, pan, processing_code, transaction_amount, transmission_date_time, stan,
		local_time_date, expiration_date, mcc, pos_entry_mode, card_sequence_number,
		pos_condition_code, track_2_data, rrn, terminal_id, merchant_id,
		card_acceptor_name_location, currency_code, pin_data, icc_emv_system_related_data,
		authorization_id_response, response_code, created_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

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

func (r *AuthorizationRepository) ExistsByDuplicateKey(ctx context.Context, key domain.DuplicateKey) (bool, error) {
	var one int
	err := r.db.QueryRowContext(
		ctx,
		existsByDuplicateKeyQuery,
		key.RRN,
		key.STAN,
		key.TerminalID,
		key.MerchantID,
		key.MTI,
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
		auth.MTI,
		auth.PAN,
		auth.ProcessingCode,
		auth.TransactionAmount,
		auth.TransmissionDateTime,
		auth.STAN,
		auth.LocalTimeDate,
		auth.ExpirationDate,
		auth.MCC,
		auth.POSEntryMode,
		auth.CardSequenceNumber,
		auth.POSConditionCode,
		auth.Track2Data,
		auth.RRN,
		auth.TerminalID,
		auth.MerchantID,
		auth.CardAcceptorNameLocation,
		auth.CurrencyCode,
		auth.PinData,
		auth.ICCEMVSystemRelatedData,
		auth.AuthorizationIDResponse,
		auth.ResponseCode,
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
