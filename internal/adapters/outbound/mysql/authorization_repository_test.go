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

func sampleAuthorization() domain.Authorization {
	return domain.Authorization{
		MTI:                      "0100",
		PAN:                      "4111111111111111",
		ProcessingCode:           "003000",
		TransactionAmount:        1234,
		TransmissionDateTime:     "1227120000",
		STAN:                     "000123",
		LocalTimeDate:            "1200001227",
		ExpirationDate:           "1230",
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
		AuthorizationIDResponse:  "ABC123",
		ResponseCode:             "00",
		CreatedAt:                time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC),
	}
}

func TestExistsByDuplicateKey(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		state := &fakeState{exists: false}
		repo := NewAuthorizationRepository(openFakeDB(t, state))
		key := domain.DuplicateKey{RRN: "R", STAN: "S", TerminalID: "T", MerchantID: "M", MTI: "0100"}

		exists, err := repo.ExistsByDuplicateKey(context.Background(), key)

		require.NoError(t, err)
		assert.False(t, exists)
		assert.Equal(t, 1, state.queryCalls)
		require.Len(t, state.lastQueryArgs, 5)
		assert.Equal(t, "R", state.lastQueryArgs[0].Value)
		assert.Equal(t, "S", state.lastQueryArgs[1].Value)
		assert.Equal(t, "T", state.lastQueryArgs[2].Value)
		assert.Equal(t, "M", state.lastQueryArgs[3].Value)
		assert.Equal(t, "0100", state.lastQueryArgs[4].Value)
	})

	t.Run("found", func(t *testing.T) {
		state := &fakeState{exists: true}
		repo := NewAuthorizationRepository(openFakeDB(t, state))

		exists, err := repo.ExistsByDuplicateKey(context.Background(), domain.DuplicateKey{})

		require.NoError(t, err)
		assert.True(t, exists)
	})

	t.Run("error", func(t *testing.T) {
		state := &fakeState{existsErr: errors.New("db down")}
		repo := NewAuthorizationRepository(openFakeDB(t, state))

		exists, err := repo.ExistsByDuplicateKey(context.Background(), domain.DuplicateKey{})

		require.Error(t, err)
		assert.False(t, exists)
		assert.EqualError(t, err, "db down")
	})
}

func TestRunInTransactionInsertAndCommit(t *testing.T) {
	state := &fakeState{}
	repo := NewAuthorizationRepository(openFakeDB(t, state))
	auth := sampleAuthorization()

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
	require.Len(t, args, 23)
	assert.Equal(t, auth.MTI, args[0])
	assert.Equal(t, auth.PAN, args[1])
	assert.Equal(t, auth.ProcessingCode, args[2])
	assert.Equal(t, auth.TransactionAmount, args[3])
	assert.Equal(t, auth.TransmissionDateTime, args[4])
	assert.Equal(t, auth.STAN, args[5])
	assert.Equal(t, auth.LocalTimeDate, args[6])
	assert.Equal(t, auth.ExpirationDate, args[7])
	assert.Equal(t, auth.MCC, args[8])
	assert.Equal(t, auth.POSEntryMode, args[9])
	assert.Equal(t, auth.CardSequenceNumber, args[10])
	assert.Equal(t, auth.POSConditionCode, args[11])
	assert.Equal(t, auth.Track2Data, args[12])
	assert.Equal(t, auth.RRN, args[13])
	assert.Equal(t, auth.TerminalID, args[14])
	assert.Equal(t, auth.MerchantID, args[15])
	assert.Equal(t, auth.CardAcceptorNameLocation, args[16])
	assert.Equal(t, auth.CurrencyCode, args[17])
	assert.Equal(t, auth.PinData, args[18])
	assert.Equal(t, auth.ICCEMVSystemRelatedData, args[19])
	assert.Equal(t, auth.AuthorizationIDResponse, args[20])
	assert.Equal(t, auth.ResponseCode, args[21])
	createdAt, ok := args[22].(time.Time)
	require.True(t, ok)
	assert.True(t, createdAt.Equal(auth.CreatedAt))
	assert.Equal(t, time.UTC, createdAt.Location())
}

func TestRunInTransactionRollbackOnCallbackError(t *testing.T) {
	state := &fakeState{}
	repo := NewAuthorizationRepository(openFakeDB(t, state))
	callbackErr := errors.New("publish failed")

	err := repo.RunInTransaction(context.Background(), func(tx ports.Transaction) error {
		require.NoError(t, tx.Insert(context.Background(), sampleAuthorization()))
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
		return tx.Insert(context.Background(), sampleAuthorization())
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
		return tx.Insert(context.Background(), sampleAuthorization())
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
