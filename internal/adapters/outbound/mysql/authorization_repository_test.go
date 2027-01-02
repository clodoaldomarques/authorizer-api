package mysql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/adapters/pismowire"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeState struct {
	mu sync.Mutex

	exists    bool
	existsErr error

	beginErr    error
	insertErr   error
	commitErr   error
	rollbackErr error
	pingErr     error

	beginCalls    int
	commitCalls   int
	rollbackCalls int
	queryCalls    int
	execCalls     int
	pingCalls     int

	lastQueryArgs  []driver.NamedValue
	lastInsertArgs []driver.NamedValue
	pending        [][]driver.Value
	committed      [][]driver.Value
}

type fakeDriver struct {
	state *fakeState
}

func (d *fakeDriver) Open(name string) (driver.Conn, error) {
	return &fakeConn{state: d.state}, nil
}

type fakeConn struct {
	state *fakeState
}

var (
	_ driver.Conn           = (*fakeConn)(nil)
	_ driver.QueryerContext = (*fakeConn)(nil)
	_ driver.ExecerContext  = (*fakeConn)(nil)
	_ driver.ConnBeginTx    = (*fakeConn)(nil)
	_ driver.Pinger         = (*fakeConn)(nil)
)

func (c *fakeConn) Prepare(query string) (driver.Stmt, error) {
	return nil, errors.New("prepare not supported")
}

func (c *fakeConn) Close() error { return nil }

func (c *fakeConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *fakeConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.state.beginCalls++
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.state.beginErr != nil {
		return nil, c.state.beginErr
	}
	return &fakeTx{state: c.state}, nil
}

func (c *fakeConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.state.queryCalls++
	c.state.lastQueryArgs = append([]driver.NamedValue(nil), args...)
	if c.state.existsErr != nil {
		return nil, c.state.existsErr
	}
	return &fakeRows{exists: c.state.exists}, nil
}

func (c *fakeConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.state.execCalls++
	c.state.lastInsertArgs = append([]driver.NamedValue(nil), args...)
	if c.state.insertErr != nil {
		return nil, c.state.insertErr
	}
	values := make([]driver.Value, len(args))
	for i, arg := range args {
		values[i] = arg.Value
	}
	c.state.pending = append(c.state.pending, values)
	return driver.RowsAffected(1), nil
}

func (c *fakeConn) Ping(ctx context.Context) error {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.state.pingCalls++
	return c.state.pingErr
}

type fakeTx struct {
	state *fakeState
}

func (t *fakeTx) Commit() error {
	t.state.mu.Lock()
	defer t.state.mu.Unlock()
	t.state.commitCalls++
	if t.state.commitErr != nil {
		return t.state.commitErr
	}
	t.state.committed = append(t.state.committed, t.state.pending...)
	t.state.pending = nil
	return nil
}

func (t *fakeTx) Rollback() error {
	t.state.mu.Lock()
	defer t.state.mu.Unlock()
	t.state.rollbackCalls++
	t.state.pending = nil
	return t.state.rollbackErr
}

type fakeRows struct {
	exists bool
	done   bool
}

func (r *fakeRows) Columns() []string { return []string{"1"} }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.done || !r.exists {
		return io.EOF
	}
	r.done = true
	dest[0] = int64(1)
	return nil
}

var fakeDriverCounter int

func openFakeDB(t *testing.T, state *fakeState) *sql.DB {
	t.Helper()
	fakeDriverCounter++
	name := fmt.Sprintf("authorizer-fake-mysql-%d", fakeDriverCounter)
	sql.Register(name, &fakeDriver{state: state})
	db, err := sql.Open(name, "")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

const fullAuthorizationJSON = `{
  "id": "1111",
  "entity": "transaction",
  "fields": {
    "mti": "0100",
    "card_id": 1234,
    "account_id": 5678,
    "amount_transaction": 10,
    "amount_local": 20.5,
    "amount_settlement": 30.25,
    "transaction_timestamp": "2026-12-27T12:00:00",
    "processing_code": "003000",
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
    "entry_mode": "051",
    "mcc": "5411",
    "card_type": "PLASTIC",
    "country_code": "076",
    "chip_validation": true,
    "postal_code": "31404",
    "chip_cryptogram_information_data": "80",
    "chip_transaction_date": "190425",
    "chip_transaction_type": "chip",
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
    "terminal_capability": "cap",
    "tvr": "0000248000",
    "cvr": "0110A040002A00000000000000000000FF",
    "number_of_installments": 3,
    "network_score": "42.5",
    "pos_postal_code": "22222222",
    "acquirer_code": "acq",
    "denial_code": "CED",
    "financial_network_code": "ABC",
    "banknet_reference_number": "123456",
    "original_network_data": {"iso": "raw"},
    "cvv_presence": true,
    "password_present": true,
    "account_type": "30",
    "validation_results": [{"name": "ARQC", "status": "APPROVED"}],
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
    "arbitrary": {"nested": true},
    "account_owner_data": [{"account_owner_type": "PRIMARY_OWNER"}],
    "additional_service_result_data": {"account_name_request_result": "NAME_MATCH_PERFORMED"},
    "additional_service_request_data": {"account_name_request": "I"}
  }
}`

func sampleAuthorization(t *testing.T) domain.Authorization {
	t.Helper()
	auth, err := pismowire.DecodeAndValidate([]byte(fullAuthorizationJSON))
	require.NoError(t, err)
	auth.Decision = domain.ApprovedDecision()
	auth.CreatedAt = time.Date(2026, 12, 27, 12, 0, 0, 123000000, time.UTC)
	return auth
}

func TestExistsByAuthorizationID(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		state := &fakeState{exists: false}
		repo := NewAuthorizationRepository(openFakeDB(t, state))

		exists, err := repo.ExistsByAuthorizationID(context.Background(), "1111")

		require.NoError(t, err)
		assert.False(t, exists)
		assert.Equal(t, 1, state.queryCalls)
		require.Len(t, state.lastQueryArgs, 1)
		assert.Equal(t, "1111", state.lastQueryArgs[0].Value)
	})

	t.Run("found", func(t *testing.T) {
		state := &fakeState{exists: true}
		repo := NewAuthorizationRepository(openFakeDB(t, state))

		exists, err := repo.ExistsByAuthorizationID(context.Background(), "1111")

		require.NoError(t, err)
		assert.True(t, exists)
	})

	t.Run("error", func(t *testing.T) {
		state := &fakeState{existsErr: errors.New("db down")}
		repo := NewAuthorizationRepository(openFakeDB(t, state))

		exists, err := repo.ExistsByAuthorizationID(context.Background(), "1111")

		require.Error(t, err)
		assert.False(t, exists)
		assert.EqualError(t, err, "db down")
	})
}

func TestRunInTransactionInsertAndCommit(t *testing.T) {
	state := &fakeState{}
	repo := NewAuthorizationRepository(openFakeDB(t, state))
	auth := sampleAuthorization(t)

	err := repo.RunInTransaction(context.Background(), func(tx ports.Transaction) error {
		return tx.Insert(context.Background(), auth)
	})

	require.NoError(t, err)
	assert.Equal(t, 1, state.beginCalls)
	assert.Equal(t, 1, state.execCalls)
	assert.Equal(t, 1, state.commitCalls)
	assert.Equal(t, 0, state.rollbackCalls)
	require.Len(t, state.committed, 1)
	args := state.committed[0]
	require.Len(t, args, 75)

	assert.Equal(t, "1111", args[0])
	assert.Equal(t, "transaction", args[1])
	assert.Equal(t, auth.MTI, args[2])
	assert.Equal(t, int64(1234), args[3])
	assert.Equal(t, int64(5678), args[4])
	assert.Equal(t, "10.00", args[5])
	assert.Equal(t, "20.50", args[6])
	assert.Equal(t, "30.25", args[7])
	timestamp, ok := args[8].(time.Time)
	require.True(t, ok)
	assert.Equal(t, time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC), timestamp.UTC())
	assert.Equal(t, "003000", args[9])
	assert.Equal(t, "986", args[10])
	assert.Equal(t, "Mastercard", args[11])
	assert.Equal(t, "687555537877464", args[12])
	assert.Equal(t, "PISMO", args[13])
	assert.Equal(t, "SAO PAULO", args[14])
	assert.Equal(t, "BRA", args[15])
	assert.Equal(t, "12300004", args[16])
	assert.Equal(t, "43", args[17])
	assert.Equal(t, "[748,652,998]", args[18])
	assert.Equal(t, "CVV_PRESENT", args[19])
	assert.Equal(t, "051", args[20])
	assert.Equal(t, "5411", args[21])
	assert.Equal(t, "PLASTIC", args[22])
	assert.Equal(t, "076", args[23])
	assert.Equal(t, true, args[24])
	assert.Equal(t, "31404", args[25])
	assert.Equal(t, "80", args[26])
	assert.Equal(t, "190425", args[27])
	assert.Equal(t, "chip", args[28])
	assert.Equal(t, "000000000010", args[29])
	assert.Equal(t, "0076", args[30])
	assert.Equal(t, "0076", args[31])
	assert.Equal(t, "076", args[32])
	assert.Equal(t, "420300", args[33])
	assert.Equal(t, "E0F0C8", args[34])
	assert.Equal(t, "string", args[35])
	assert.Equal(t, "3900", args[36])
	assert.Equal(t, "12345", args[37])
	assert.Equal(t, "00", args[38])
	assert.Equal(t, "15469", args[39])
	assert.Equal(t, "5600001085571", args[40])
	assert.Equal(t, "ABCD12", args[41])
	assert.Equal(t, "ABCD12", args[42])
	assert.Equal(t, "00", args[43])
	assert.Equal(t, "cap", args[44])
	assert.Equal(t, "0000248000", args[45])
	assert.Equal(t, "0110A040002A00000000000000000000FF", args[46])
	assert.Equal(t, int64(3), args[47])
	assert.Equal(t, "42.5", args[48])
	assert.Equal(t, "22222222", args[49])
	assert.Equal(t, "acq", args[50])
	assert.Equal(t, "CED", args[51])
	assert.Equal(t, "ABC", args[52])
	assert.Equal(t, "123456", args[53])
	assert.JSONEq(t, `{"iso":"raw"}`, args[54].(string))
	assert.Equal(t, true, args[55])
	assert.Equal(t, true, args[56])
	assert.Equal(t, "30", args[57])
	assert.JSONEq(t, `[{"name":"ARQC","status":"APPROVED"}]`, args[58].(string))
	assert.Equal(t, int64(0), args[59])
	assert.Equal(t, int64(1234), args[60])
	assert.Equal(t, "1234", args[61])
	assert.Equal(t, "999", args[62])
	assert.Equal(t, "Production St.", args[63])
	assert.Equal(t, true, args[64])
	assert.Equal(t, true, args[65])
	assert.Equal(t, false, args[66])
	assert.JSONEq(t, `{"arbitrary":{"nested":true},"account_owner_data":[{"account_owner_type":"PRIMARY_OWNER"}],"additional_service_result_data":{"account_name_request_result":"NAME_MATCH_PERFORMED"},"additional_service_request_data":{"account_name_request":"I"}}`, args[67].(string))
	assert.JSONEq(t, `[{"account_owner_type":"PRIMARY_OWNER"}]`, args[68].(string))
	assert.JSONEq(t, `{"account_name_request_result":"NAME_MATCH_PERFORMED"}`, args[69].(string))
	assert.JSONEq(t, `{"account_name_request":"I"}`, args[70].(string))
	assert.Equal(t, true, args[71])
	assert.Equal(t, "00", args[72])
	assert.Nil(t, args[73])
	createdAt, ok := args[74].(time.Time)
	require.True(t, ok)
	assert.True(t, createdAt.Equal(auth.CreatedAt))
	assert.Equal(t, time.UTC, createdAt.Location())
}

func TestInsertNullableFieldsAndDeclineDecision(t *testing.T) {
	state := &fakeState{}
	repo := NewAuthorizationRepository(openFakeDB(t, state))
	auth := sampleAuthorization(t)
	minimalJSON := `{
	  "id": "2222",
	  "entity": "transaction",
	  "fields": {
	    "mti": "0100",
	    "card_id": 1,
	    "account_id": 2,
	    "amount_local": 5,
	    "amount_settlement": 5,
	    "transaction_timestamp": "2026-12-27 12:00:00",
	    "processing_code": "00",
	    "currency": "986",
	    "cardholder_postal_code": "12345",
	    "authorization_code": "ABCD12",
	    "response_code": "51",
	    "original_network_data": {},
	    "cardholder_street_number": "1",
	    "cardholder_street_address": "Street"
	  }
	}`
	decoded, err := pismowire.DecodeAndValidate([]byte(minimalJSON))
	require.NoError(t, err)
	auth = decoded
	auth.Decision = domain.InsufficientBalanceDecision()
	auth.CreatedAt = time.Date(2026, 12, 27, 12, 0, 0, 123000000, time.UTC)

	err = repo.RunInTransaction(context.Background(), func(tx ports.Transaction) error {
		return tx.Insert(context.Background(), auth)
	})

	require.NoError(t, err)
	args := state.committed[0]
	require.Len(t, args, 75)
	assert.Equal(t, "2222", args[0])
	assert.Nil(t, args[5])
	assert.Equal(t, "5.00", args[6])
	assert.Equal(t, "5.00", args[7])
	assert.Nil(t, args[11])
	assert.Nil(t, args[19])
	assert.Nil(t, args[24])
	assert.Equal(t, "51", args[43])
	assert.Nil(t, args[47])
	assert.Nil(t, args[48])
	assert.Equal(t, "{}", args[54])
	assert.Nil(t, args[58])
	assert.Nil(t, args[67])
	assert.Nil(t, args[68])
	assert.Nil(t, args[69])
	assert.Nil(t, args[70])
	assert.Equal(t, false, args[71])
	assert.Equal(t, "51", args[72])
	assert.Equal(t, "02", args[73])
}

func TestInsertAuthenticationDeniedDecision(t *testing.T) {
	state := &fakeState{}
	repo := NewAuthorizationRepository(openFakeDB(t, state))
	auth := sampleAuthorization(t)
	auth.Decision = domain.AuthenticationDeniedDecision()

	err := repo.RunInTransaction(context.Background(), func(tx ports.Transaction) error {
		return tx.Insert(context.Background(), auth)
	})

	require.NoError(t, err)
	require.Len(t, state.committed, 1)
	args := state.committed[0]
	require.Len(t, args, 75)
	assert.Equal(t, false, args[71])
	assert.Equal(t, "55", args[72])
	assert.Equal(t, "03", args[73])
}

func TestRunInTransactionRollbackOnCallbackError(t *testing.T) {
	state := &fakeState{}
	repo := NewAuthorizationRepository(openFakeDB(t, state))
	callbackErr := errors.New("publish failed")

	err := repo.RunInTransaction(context.Background(), func(tx ports.Transaction) error {
		require.NoError(t, tx.Insert(context.Background(), sampleAuthorization(t)))
		return callbackErr
	})

	require.ErrorIs(t, err, callbackErr)
	assert.Equal(t, 1, state.beginCalls)
	assert.Equal(t, 1, state.execCalls)
	assert.Equal(t, 1, state.rollbackCalls)
	assert.Equal(t, 0, state.commitCalls)
	assert.Empty(t, state.committed)
	assert.Empty(t, state.pending)
}

func TestRunInTransactionDuplicateMapsToErrDuplicate(t *testing.T) {
	state := &fakeState{insertErr: &mysqlDriver.MySQLError{Number: 1062, Message: "Duplicate entry"}}
	repo := NewAuthorizationRepository(openFakeDB(t, state))

	err := repo.RunInTransaction(context.Background(), func(tx ports.Transaction) error {
		return tx.Insert(context.Background(), sampleAuthorization(t))
	})

	require.ErrorIs(t, err, domain.ErrDuplicate)
	assert.Equal(t, 1, state.rollbackCalls)
	assert.Equal(t, 0, state.commitCalls)
	assert.Empty(t, state.committed)
}

func TestRunInTransactionBeginError(t *testing.T) {
	state := &fakeState{beginErr: errors.New("begin failed")}
	repo := NewAuthorizationRepository(openFakeDB(t, state))

	err := repo.RunInTransaction(context.Background(), func(tx ports.Transaction) error {
		t.Fatal("callback must not run")
		return nil
	})

	require.EqualError(t, err, "begin failed")
	assert.Equal(t, 1, state.beginCalls)
	assert.Equal(t, 0, state.commitCalls)
	assert.Equal(t, 0, state.rollbackCalls)
}

func TestRunInTransactionCommitError(t *testing.T) {
	state := &fakeState{commitErr: errors.New("commit failed")}
	repo := NewAuthorizationRepository(openFakeDB(t, state))

	err := repo.RunInTransaction(context.Background(), func(tx ports.Transaction) error {
		return tx.Insert(context.Background(), sampleAuthorization(t))
	})

	require.EqualError(t, err, "commit failed")
	assert.Equal(t, 1, state.commitCalls)
	// database/sql does not invoke the driver Rollback after a failed Commit.
	assert.Equal(t, 0, state.rollbackCalls)
	assert.Empty(t, state.committed)
}

func TestHealthChecker(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		state := &fakeState{}
		checker := NewHealthChecker(openFakeDB(t, state))

		require.NoError(t, checker.Health(context.Background()))
		assert.Equal(t, 1, state.pingCalls)
	})

	t.Run("error", func(t *testing.T) {
		state := &fakeState{pingErr: errors.New("ping failed")}
		checker := NewHealthChecker(openFakeDB(t, state))

		err := checker.Health(context.Background())

		require.EqualError(t, err, "ping failed")
	})
}
