package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func scalarPtr(value domain.Scalar) *domain.Scalar {
	return &value
}

func sampleAuthorization() domain.Authorization {
	cardID := int64(1234)
	accountID := int64(1234)
	amountLocal := decimal.RequireFromString("10")
	amountSettlement := decimal.RequireFromString("10.5")
	return domain.Authorization{
		ID:                      "1111",
		Entity:                  "transaction",
		MTI:                     "0100",
		CardID:                  &cardID,
		AccountID:               &accountID,
		AmountLocal:             &amountLocal,
		AmountSettlement:        &amountSettlement,
		Timestamp:               time.Date(2019, 5, 9, 15, 52, 0, 0, time.UTC),
		ProcessingCode:          "003000",
		Currency:                "986",
		CardholderPostalCode:    scalarPtr(domain.NewScalar("12345", false)),
		AuthorizationCode:       "ABCD12",
		ResponseCode:            "00",
		OriginalNetworkData:     map[string]any{},
		CardholderStreetNumber:  scalarPtr(domain.NewScalar("999", false)),
		CardholderStreetAddress: "Production St.",
		CardMetadata:            map[string]any{"arbitrary": map[string]any{"nested": true}},
	}
}

type fakeRepo struct {
	exists      bool
	existsErr   error
	insertErr   error
	existsCalls int
	insertCalls int
	txCalls     int
	commits     int
	rollbacks   int
	inserted    []domain.Authorization
	committed   []domain.Authorization
	order       *[]string
}

func (r *fakeRepo) ExistsByAuthorizationID(_ context.Context, _ string) (bool, error) {
	r.existsCalls++
	return r.exists, r.existsErr
}

func (r *fakeRepo) RunInTransaction(_ context.Context, fn func(tx ports.Transaction) error) error {
	r.txCalls++
	tx := &fakeTx{repo: r}
	if err := fn(tx); err != nil {
		r.rollbacks++
		if r.order != nil {
			*r.order = append(*r.order, "rollback")
		}
		return err
	}
	r.commits++
	r.committed = append(r.committed, tx.pending...)
	if r.order != nil {
		*r.order = append(*r.order, "commit")
	}
	return nil
}

type fakeTx struct {
	repo    *fakeRepo
	pending []domain.Authorization
}

func (t *fakeTx) Insert(_ context.Context, auth domain.Authorization) error {
	t.repo.insertCalls++
	if t.repo.order != nil {
		*t.repo.order = append(*t.repo.order, "insert")
	}
	if t.repo.insertErr != nil {
		return t.repo.insertErr
	}
	t.repo.inserted = append(t.repo.inserted, auth)
	t.pending = append(t.pending, auth)
	return nil
}

type fakeAuthenticator struct {
	approved bool
	err      error
	fn       func(ctx context.Context, auth domain.Authorization) (bool, error)
	calls    int
	gotAuth  domain.Authorization
	gotMeta  ports.RequestMetadata
	order    *[]string
}

func (a *fakeAuthenticator) Authenticate(ctx context.Context, auth domain.Authorization, meta ports.RequestMetadata) (bool, error) {
	a.calls++
	a.gotAuth = auth
	a.gotMeta = meta
	if a.order != nil {
		*a.order = append(*a.order, "auth")
	}
	if a.fn != nil {
		return a.fn(ctx, auth)
	}
	return a.approved, a.err
}

type fakeFraud struct {
	approved bool
	err      error
	fn       func(ctx context.Context, auth domain.Authorization) (bool, error)
	calls    int
	gotAuth  domain.Authorization
	gotMeta  ports.RequestMetadata
	order    *[]string
}

func (f *fakeFraud) EvaluateFraud(ctx context.Context, auth domain.Authorization, meta ports.RequestMetadata) (bool, error) {
	f.calls++
	f.gotAuth = auth
	f.gotMeta = meta
	if f.order != nil {
		*f.order = append(*f.order, "fraud")
	}
	if f.fn != nil {
		return f.fn(ctx, auth)
	}
	return f.approved, f.err
}

type fakeBalance struct {
	err     error
	fn      func(ctx context.Context, req ports.BalanceBlockRequest) error
	calls   int
	gotReq  ports.BalanceBlockRequest
	gotMeta ports.RequestMetadata
	order   *[]string
}

func (b *fakeBalance) Block(ctx context.Context, req ports.BalanceBlockRequest, meta ports.RequestMetadata) error {
	b.calls++
	b.gotReq = req
	b.gotMeta = meta
	if b.order != nil {
		*b.order = append(*b.order, "balance")
	}
	if b.fn != nil {
		return b.fn(ctx, req)
	}
	return b.err
}

type fakePublisher struct {
	err     error
	fn      func(ctx context.Context, auth domain.Authorization) error
	calls   int
	gotAuth domain.Authorization
	gotMeta ports.RequestMetadata
	order   *[]string
}

func (p *fakePublisher) Publish(ctx context.Context, auth domain.Authorization, meta ports.RequestMetadata) error {
	p.calls++
	p.gotAuth = auth
	p.gotMeta = meta
	if p.order != nil {
		*p.order = append(*p.order, "publish")
	}
	if p.fn != nil {
		return p.fn(ctx, auth)
	}
	return p.err
}

type flow struct {
	repo      *fakeRepo
	auth      *fakeAuthenticator
	fraud     *fakeFraud
	balance   *fakeBalance
	publisher *fakePublisher
	useCase   *AuthorizeUseCase
	order     []string
	now       time.Time
}

func newFlow() *flow {
	order := []string{}
	f := &flow{
		repo:      &fakeRepo{order: &order},
		auth:      &fakeAuthenticator{approved: true, order: &order},
		fraud:     &fakeFraud{order: &order},
		balance:   &fakeBalance{order: &order},
		publisher: &fakePublisher{order: &order},
		order:     order,
		now:       time.Date(2026, 12, 30, 12, 0, 0, 123000000, time.UTC),
	}
	f.useCase = NewAuthorizeUseCase(f.repo, f.auth, f.fraud, f.balance, f.publisher)
	f.useCase.now = func() time.Time { return f.now }
	f.useCase.newCorrID = func() string { return "0f4d2b1a-6c3e-4d5f-8a9b-0c1d2e3f4a5b" }
	return f
}

func (f *flow) syncOrder() {
	f.repo.order = &f.order
	f.auth.order = &f.order
	f.fraud.order = &f.order
	f.balance.order = &f.order
	f.publisher.order = &f.order
}

func sampleInput(t *testing.T) ports.AuthorizeInput {
	t.Helper()
	return ports.AuthorizeInput{
		Authorization: sampleAuthorization(),
		XCID:          "cid-1",
		XTenant:       "TN-12345678",
	}
}

func TestAuthorizeApprovedFlow(t *testing.T) {
	f := newFlow()
	f.syncOrder()
	f.fraud.approved = true

	result, err := f.useCase.Authorize(context.Background(), sampleInput(t))

	require.NoError(t, err)
	assert.Equal(t, ports.AuthorizeResult{
		IsApproved:   true,
		ResponseCode: "00",
	}, result)
	assert.Equal(t, []string{"auth", "fraud", "balance", "insert", "publish", "commit"}, f.order)

	assert.Equal(t, 1, f.repo.existsCalls)
	assert.Equal(t, 1, f.auth.calls)
	assert.Equal(t, "1111", f.auth.gotAuth.ID)
	assert.Equal(t, "transaction", f.auth.gotAuth.Entity)
	assert.Equal(t, "003000", f.auth.gotAuth.ProcessingCode)
	assert.Equal(t, map[string]any{"arbitrary": map[string]any{"nested": true}}, f.auth.gotAuth.CardMetadata)
	assert.Equal(t, ports.RequestMetadata{CID: "cid-1", Tenant: "TN-12345678"}, f.auth.gotMeta)

	assert.Equal(t, 1, f.fraud.calls)
	assert.Equal(t, "1111", f.fraud.gotAuth.ID)
	assert.Equal(t, "transaction", f.fraud.gotAuth.Entity)
	assert.Equal(t, "003000", f.fraud.gotAuth.ProcessingCode)
	assert.Equal(t, map[string]any{"arbitrary": map[string]any{"nested": true}}, f.fraud.gotAuth.CardMetadata)
	assert.Equal(t, ports.RequestMetadata{CID: "cid-1", Tenant: "TN-12345678"}, f.fraud.gotMeta)

	assert.Equal(t, 1, f.balance.calls)
	assert.Equal(t, "003000", f.balance.gotReq.ProcessingCode)
	assert.Equal(t, "1234", f.balance.gotReq.AccountID)
	assert.Equal(t, "TN-12345678", f.balance.gotReq.OrgID)
	assert.Equal(t, "10.50", f.balance.gotReq.Amount)
	_, err = uuid.Parse(f.balance.gotReq.CorrelationID)
	assert.NoError(t, err)
	assert.Equal(t, ports.RequestMetadata{CID: "cid-1", Tenant: "TN-12345678"}, f.balance.gotMeta)

	assert.Equal(t, 1, f.repo.txCalls)
	assert.Equal(t, 1, f.repo.commits)
	assert.Equal(t, 0, f.repo.rollbacks)
	require.Len(t, f.repo.committed, 1)
	persisted := f.repo.committed[0]
	assert.Equal(t, "1111", persisted.ID)
	assert.Equal(t, "transaction", persisted.Entity)
	assert.Equal(t, "003000", persisted.ProcessingCode)
	assert.Equal(t, map[string]any{"arbitrary": map[string]any{"nested": true}}, persisted.CardMetadata)
	assert.Equal(t, domain.ApprovedDecision(), persisted.Decision)
	assert.True(t, persisted.CreatedAt.Equal(f.now))

	assert.Equal(t, 1, f.publisher.calls)
	assert.Equal(t, persisted, f.publisher.gotAuth)
	assert.Equal(t, ports.RequestMetadata{CID: "cid-1", Tenant: "TN-12345678"}, f.publisher.gotMeta)
}

func TestAuthorizeAuthenticationDeniedPersistsWithoutSNSOrIntegrations(t *testing.T) {
	f := newFlow()
	f.syncOrder()
	f.auth.approved = false

	result, err := f.useCase.Authorize(context.Background(), sampleInput(t))

	require.NoError(t, err)
	assert.Equal(t, ports.AuthorizeResult{
		IsApproved:         false,
		ResponseCode:       "55",
		MerchantDenialCode: "03",
	}, result)
	assert.Equal(t, []string{"auth", "insert", "commit"}, f.order)
	assert.Equal(t, 1, f.auth.calls)
	assert.Equal(t, 0, f.fraud.calls)
	assert.Equal(t, 0, f.balance.calls)
	assert.Equal(t, 0, f.publisher.calls)
	assert.Equal(t, 1, f.repo.commits)
	assert.Equal(t, 0, f.repo.rollbacks)
	require.Len(t, f.repo.committed, 1)
	assert.Equal(t, "1111", f.repo.committed[0].ID)
	assert.Equal(t, domain.AuthenticationDeniedDecision(), f.repo.committed[0].Decision)
	assert.True(t, f.repo.committed[0].CreatedAt.Equal(f.now))
}

func TestAuthorizeAuthenticationDeniedDuplicateOnInsert(t *testing.T) {
	f := newFlow()
	f.syncOrder()
	f.auth.approved = false
	f.repo.insertErr = domain.ErrDuplicate

	result, err := f.useCase.Authorize(context.Background(), sampleInput(t))

	require.NoError(t, err)
	assert.Equal(t, ports.AuthorizeResult{
		IsApproved:         false,
		ResponseCode:       "94",
		MerchantDenialCode: "03",
	}, result)
	assert.Equal(t, []string{"auth", "insert", "rollback"}, f.order)
	assert.Equal(t, 0, f.fraud.calls)
	assert.Equal(t, 0, f.balance.calls)
	assert.Equal(t, 0, f.publisher.calls)
	assert.Equal(t, 0, f.repo.commits)
	assert.Equal(t, 1, f.repo.rollbacks)
	assert.Empty(t, f.repo.committed)
}

func TestAuthorizeFraudDeniedPersistsWithoutSNS(t *testing.T) {
	f := newFlow()
	f.syncOrder()
	f.fraud.approved = false

	result, err := f.useCase.Authorize(context.Background(), sampleInput(t))

	require.NoError(t, err)
	assert.Equal(t, ports.AuthorizeResult{
		IsApproved:         false,
		ResponseCode:       "05",
		MerchantDenialCode: "03",
	}, result)
	assert.Equal(t, []string{"auth", "fraud", "insert", "commit"}, f.order)
	assert.Equal(t, 1, f.auth.calls)
	assert.Equal(t, 0, f.balance.calls)
	assert.Equal(t, 0, f.publisher.calls)
	assert.Equal(t, 1, f.repo.commits)
	require.Len(t, f.repo.committed, 1)
	assert.Equal(t, domain.FraudDeniedDecision(), f.repo.committed[0].Decision)
}

func TestAuthorizeInsufficientBalancePersistsWithoutSNS(t *testing.T) {
	f := newFlow()
	f.syncOrder()
	f.fraud.approved = true
	f.balance.err = domain.ErrInsufficientBalance

	result, err := f.useCase.Authorize(context.Background(), sampleInput(t))

	require.NoError(t, err)
	assert.Equal(t, ports.AuthorizeResult{
		IsApproved:         false,
		ResponseCode:       "51",
		MerchantDenialCode: "02",
	}, result)
	assert.Equal(t, []string{"auth", "fraud", "balance", "insert", "commit"}, f.order)
	assert.Equal(t, 1, f.auth.calls)
	assert.Equal(t, 0, f.publisher.calls)
	assert.Equal(t, 1, f.repo.commits)
	require.Len(t, f.repo.committed, 1)
	assert.Equal(t, domain.InsufficientBalanceDecision(), f.repo.committed[0].Decision)
}

func TestAuthorizeDuplicateBeforeAuthenticationAndIntegrations(t *testing.T) {
	f := newFlow()
	f.repo.exists = true

	result, err := f.useCase.Authorize(context.Background(), sampleInput(t))

	require.NoError(t, err)
	assert.Equal(t, ports.AuthorizeResult{
		IsApproved:         false,
		ResponseCode:       "94",
		MerchantDenialCode: "03",
	}, result)
	assert.Equal(t, 1, f.repo.existsCalls)
	assert.Equal(t, 0, f.auth.calls)
	assert.Equal(t, 0, f.fraud.calls)
	assert.Equal(t, 0, f.balance.calls)
	assert.Equal(t, 0, f.repo.txCalls)
	assert.Equal(t, 0, f.publisher.calls)
}

func TestAuthorizeDuplicateOnInsert1062(t *testing.T) {
	f := newFlow()
	f.syncOrder()
	f.fraud.approved = true
	f.repo.insertErr = domain.ErrDuplicate

	result, err := f.useCase.Authorize(context.Background(), sampleInput(t))

	require.NoError(t, err)
	assert.Equal(t, ports.AuthorizeResult{
		IsApproved:         false,
		ResponseCode:       "94",
		MerchantDenialCode: "03",
	}, result)
	assert.Equal(t, []string{"auth", "fraud", "balance", "insert", "rollback"}, f.order)
	assert.Equal(t, 0, f.publisher.calls)
	assert.Equal(t, 0, f.repo.commits)
	assert.Equal(t, 1, f.repo.rollbacks)
	assert.Empty(t, f.repo.committed)
}

func TestAuthorizeFraudDeniedDuplicateOnInsert(t *testing.T) {
	f := newFlow()
	f.fraud.approved = false
	f.repo.insertErr = domain.ErrDuplicate

	result, err := f.useCase.Authorize(context.Background(), sampleInput(t))

	require.NoError(t, err)
	assert.Equal(t, ports.AuthorizeResult{
		IsApproved:         false,
		ResponseCode:       "94",
		MerchantDenialCode: "03",
	}, result)
	assert.Equal(t, 0, f.publisher.calls)
	assert.Equal(t, 0, f.repo.commits)
	assert.Equal(t, 1, f.repo.rollbacks)
}

func TestAuthorizeDuplicateCheckError(t *testing.T) {
	f := newFlow()
	f.repo.existsErr = errors.New("db down")

	_, err := f.useCase.Authorize(context.Background(), sampleInput(t))

	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrInternal)
	assert.Equal(t, 0, f.auth.calls)
	assert.Equal(t, 0, f.fraud.calls)
	assert.Equal(t, 0, f.repo.txCalls)
}

func TestAuthorizeAuthenticationTechnicalErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want error
	}{
		{"timeout", context.DeadlineExceeded, domain.ErrDependencyTimeout},
		{"unavailable", domain.ErrDependencyUnavailable, domain.ErrDependencyUnavailable},
		{"invalid response", domain.ErrInvalidDependencyResponse, domain.ErrInvalidDependencyResponse},
		{"internal", errors.New("boom"), domain.ErrInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFlow()
			f.auth.err = tt.err

			_, err := f.useCase.Authorize(context.Background(), sampleInput(t))

			require.Error(t, err)
			assert.ErrorIs(t, err, tt.want)
			assert.Equal(t, 1, f.auth.calls)
			assert.Equal(t, 0, f.fraud.calls)
			assert.Equal(t, 0, f.balance.calls)
			assert.Equal(t, 0, f.repo.txCalls)
			assert.Equal(t, 0, f.publisher.calls)
			assert.Equal(t, 0, f.repo.commits)
		})
	}
}

func TestAuthorizeAuthenticationDeadlineCancelsProcessing(t *testing.T) {
	f := newFlow()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	var deadline time.Time
	f.auth.fn = func(ctx context.Context, _ domain.Authorization) (bool, error) {
		deadline, _ = ctx.Deadline()
		<-ctx.Done()
		return false, ctx.Err()
	}

	start := time.Now()
	_, err := f.useCase.Authorize(ctx, sampleInput(t))

	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrDependencyTimeout)
	assert.False(t, deadline.IsZero())
	assert.False(t, deadline.Before(start))
	assert.False(t, deadline.After(start.Add(domain.TotalAuthorizationTimeout)))
	assert.Equal(t, 1, f.auth.calls)
	assert.Equal(t, 0, f.fraud.calls)
	assert.Equal(t, 0, f.balance.calls)
	assert.Equal(t, 0, f.repo.txCalls)
	assert.Equal(t, 0, f.publisher.calls)
}

func TestAuthorizeFraudTechnicalErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want error
	}{
		{"timeout", context.DeadlineExceeded, domain.ErrDependencyTimeout},
		{"unavailable", domain.ErrDependencyUnavailable, domain.ErrDependencyUnavailable},
		{"invalid response", domain.ErrInvalidDependencyResponse, domain.ErrInvalidDependencyResponse},
		{"internal", errors.New("boom"), domain.ErrInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFlow()
			f.fraud.err = tt.err

			_, err := f.useCase.Authorize(context.Background(), sampleInput(t))

			require.Error(t, err)
			assert.ErrorIs(t, err, tt.want)
			assert.Equal(t, 1, f.auth.calls)
			assert.Equal(t, 0, f.balance.calls)
			assert.Equal(t, 0, f.repo.txCalls)
			assert.Equal(t, 0, f.publisher.calls)
		})
	}
}

func TestAuthorizeBalanceTechnicalErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want error
	}{
		{"timeout", domain.ErrDependencyTimeout, domain.ErrDependencyTimeout},
		{"unavailable", domain.ErrDependencyUnavailable, domain.ErrDependencyUnavailable},
		{"invalid response", domain.ErrInvalidDependencyResponse, domain.ErrInvalidDependencyResponse},
		{"internal", errors.New("boom"), domain.ErrInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFlow()
			f.fraud.approved = true
			f.balance.err = tt.err

			_, err := f.useCase.Authorize(context.Background(), sampleInput(t))

			require.Error(t, err)
			assert.ErrorIs(t, err, tt.want)
			assert.Equal(t, 1, f.auth.calls)
			assert.Equal(t, 0, f.repo.txCalls)
			assert.Equal(t, 0, f.publisher.calls)
		})
	}
}

func TestAuthorizePublishFailureRollsBack(t *testing.T) {
	f := newFlow()
	f.syncOrder()
	f.fraud.approved = true
	f.publisher.err = errors.New("sns down")

	_, err := f.useCase.Authorize(context.Background(), sampleInput(t))

	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrDependencyUnavailable)
	assert.Equal(t, []string{"auth", "fraud", "balance", "insert", "publish", "rollback"}, f.order)
	assert.Equal(t, 0, f.repo.commits)
	assert.Equal(t, 1, f.repo.rollbacks)
	assert.Empty(t, f.repo.committed)
}

func TestAuthorizePublishTimeoutRollsBack(t *testing.T) {
	f := newFlow()
	f.fraud.approved = true
	f.publisher.err = context.DeadlineExceeded

	_, err := f.useCase.Authorize(context.Background(), sampleInput(t))

	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrDependencyTimeout)
	assert.Equal(t, 0, f.repo.commits)
	assert.Equal(t, 1, f.repo.rollbacks)
}

func TestAuthorizeInsertTimeoutRollsBack(t *testing.T) {
	f := newFlow()
	f.fraud.approved = true
	f.repo.insertErr = context.DeadlineExceeded

	_, err := f.useCase.Authorize(context.Background(), sampleInput(t))

	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrDependencyTimeout)
	assert.Equal(t, 0, f.publisher.calls)
	assert.Equal(t, 0, f.repo.commits)
	assert.Equal(t, 1, f.repo.rollbacks)
}

func TestAuthorizeDeclinePersistError(t *testing.T) {
	f := newFlow()
	f.fraud.approved = false
	f.repo.insertErr = errors.New("insert failed")

	_, err := f.useCase.Authorize(context.Background(), sampleInput(t))

	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrInternal)
	assert.Equal(t, 0, f.publisher.calls)
	assert.Equal(t, 0, f.repo.commits)
}

func TestAuthorizeDeadlineCancelsProcessing(t *testing.T) {
	f := newFlow()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	var deadline time.Time
	f.fraud.fn = func(ctx context.Context, _ domain.Authorization) (bool, error) {
		deadline, _ = ctx.Deadline()
		<-ctx.Done()
		return false, ctx.Err()
	}

	start := time.Now()
	_, err := f.useCase.Authorize(ctx, sampleInput(t))

	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrDependencyTimeout)
	assert.False(t, deadline.IsZero())
	assert.False(t, deadline.Before(start))
	assert.False(t, deadline.After(start.Add(domain.TotalAuthorizationTimeout)))
	assert.Equal(t, 1, f.auth.calls)
	assert.Equal(t, 0, f.balance.calls)
	assert.Equal(t, 0, f.repo.txCalls)
	assert.Equal(t, 0, f.publisher.calls)
}

func TestAuthorizeAlreadyExpiredContext(t *testing.T) {
	f := newFlow()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := f.useCase.Authorize(ctx, sampleInput(t))

	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrDependencyTimeout)
	assert.Equal(t, 0, f.repo.existsCalls)
	assert.Equal(t, 0, f.auth.calls)
	assert.Equal(t, 0, f.fraud.calls)
	assert.Equal(t, 0, f.repo.txCalls)
}

func TestTotalAuthorizationTimeout(t *testing.T) {
	assert.Equal(t, 2*time.Second, domain.TotalAuthorizationTimeout)
}
