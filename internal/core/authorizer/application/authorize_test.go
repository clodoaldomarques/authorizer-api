package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testAccountID     = "00000000-0000-4000-8000-000000000001"
	testCorrelationID = "0f4d2b1a-6c3e-4d5f-8a9b-0c1d2e3f4a5b"
)

type fakeRepo struct {
	calls          *[]string
	exists         bool
	reversalExists bool
	originalExists bool
	originalSet    bool
	queriedKeys    []domain.DuplicateKey
	existsErr      error
	beginErr       error
	insertErr      error
	commitErr      error
	committed      []domain.Authorization
	rolledBack     bool
}

func (r *fakeRepo) ExistsByDuplicateKey(ctx context.Context, key domain.DuplicateKey) (bool, error) {
	if r.calls != nil {
		*r.calls = append(*r.calls, "exists")
	}
	r.queriedKeys = append(r.queriedKeys, key)
	if r.existsErr != nil {
		return false, r.existsErr
	}
	if key.MTI == domain.MTIReversal {
		return r.reversalExists, nil
	}
	if key.MTI == domain.MTIAuthorization && r.originalSet {
		return r.originalExists, nil
	}
	return r.exists, nil
}

func (r *fakeRepo) RunInTransaction(ctx context.Context, fn func(tx ports.Transaction) error) error {
	if r.calls != nil {
		*r.calls = append(*r.calls, "tx")
	}
	if r.beginErr != nil {
		return r.beginErr
	}
	tx := &fakeTx{repo: r, calls: r.calls}
	if err := fn(tx); err != nil {
		r.rolledBack = true
		return err
	}
	if r.commitErr != nil {
		r.rolledBack = true
		return r.commitErr
	}
	if tx.inserted != nil {
		r.committed = append(r.committed, *tx.inserted)
	}
	return nil
}

type fakeTx struct {
	repo     *fakeRepo
	calls    *[]string
	inserted *domain.Authorization
}

func (t *fakeTx) Insert(ctx context.Context, auth domain.Authorization) error {
	if t.calls != nil {
		*t.calls = append(*t.calls, "insert")
	}
	if t.repo.insertErr != nil {
		return t.repo.insertErr
	}
	copyAuth := auth
	t.inserted = &copyAuth
	return nil
}

type fakePIN struct {
	calls    *[]string
	approved bool
	err      error
	onCall   func(context.Context) (bool, error)
	gotAuth  domain.Authorization
	gotMeta  ports.RequestMetadata
}

func (f *fakePIN) AuthenticatePIN(ctx context.Context, auth domain.Authorization, meta ports.RequestMetadata) (bool, error) {
	if f.calls != nil {
		*f.calls = append(*f.calls, "pin")
	}
	f.gotAuth = auth
	f.gotMeta = meta
	if f.onCall != nil {
		return f.onCall(ctx)
	}
	return f.approved, f.err
}

type fakeFraud struct {
	calls    *[]string
	approved bool
	err      error
	onCall   func(context.Context) (bool, error)
	gotAuth  domain.Authorization
	gotMeta  ports.RequestMetadata
}

func (f *fakeFraud) EvaluateFraud(ctx context.Context, auth domain.Authorization, meta ports.RequestMetadata) (bool, error) {
	if f.calls != nil {
		*f.calls = append(*f.calls, "fraud")
	}
	f.gotAuth = auth
	f.gotMeta = meta
	if f.onCall != nil {
		return f.onCall(ctx)
	}
	return f.approved, f.err
}

type fakeCard struct {
	calls     *[]string
	accountID string
	err       error
	onCall    func(context.Context) (string, error)
	gotPan    string
	gotMeta   ports.RequestMetadata
}

func (f *fakeCard) LookupAccountID(ctx context.Context, pan string, meta ports.RequestMetadata) (string, error) {
	if f.calls != nil {
		*f.calls = append(*f.calls, "card")
	}
	f.gotPan = pan
	f.gotMeta = meta
	if f.onCall != nil {
		return f.onCall(ctx)
	}
	return f.accountID, f.err
}

type fakeBalance struct {
	calls   *[]string
	err     error
	onCall  func(context.Context) error
	gotReq  ports.BalanceBlockRequest
	gotMeta ports.RequestMetadata
}

func (f *fakeBalance) Block(ctx context.Context, req ports.BalanceBlockRequest, meta ports.RequestMetadata) error {
	if f.calls != nil {
		*f.calls = append(*f.calls, "balance")
	}
	f.gotReq = req
	f.gotMeta = meta
	if f.onCall != nil {
		return f.onCall(ctx)
	}
	return f.err
}

type fakePublisher struct {
	calls     *[]string
	err       error
	onCall    func(context.Context, domain.Authorization) error
	published []domain.Authorization
	metas     []ports.RequestMetadata
}

func (f *fakePublisher) Publish(ctx context.Context, auth domain.Authorization, meta ports.RequestMetadata) error {
	if f.calls != nil {
		*f.calls = append(*f.calls, "publish")
	}
	if f.onCall != nil {
		if err := f.onCall(ctx, auth); err != nil {
			return err
		}
	}
	if f.err != nil {
		return f.err
	}
	f.published = append(f.published, auth)
	f.metas = append(f.metas, meta)
	return nil
}

func validAuthorizeInput() ports.AuthorizeInput {
	return ports.AuthorizeInput{
		AuthorizationInput: domain.AuthorizationInput{
			MTI:                      "0100",
			PAN:                      "4111111111111111",
			ProcessingCode:           "003000",
			TransactionAmount:        1234,
			TransmissionDateTime:     "1227120000",
			STAN:                     "000123",
			LocalTimeDate:            "1200001227",
			ExpirationDate:           "3012",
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
		},
		XCID:    "cid-123",
		XTenant: "TN-12345678",
	}
}

type testHarness struct {
	calls     *[]string
	repo      *fakeRepo
	pin       *fakePIN
	fraud     *fakeFraud
	card      *fakeCard
	balance   *fakeBalance
	publisher *fakePublisher
	uc        *AuthorizeUseCase
}

func newHarness() *testHarness {
	calls := &[]string{}
	h := &testHarness{calls: calls}
	h.repo = &fakeRepo{calls: calls}
	h.pin = &fakePIN{calls: calls, approved: true}
	h.fraud = &fakeFraud{calls: calls, approved: true}
	h.card = &fakeCard{calls: calls, accountID: testAccountID}
	h.balance = &fakeBalance{calls: calls}
	h.publisher = &fakePublisher{calls: calls}
	h.uc = NewAuthorizeUseCase(h.repo, h.pin, h.fraud, h.card, h.balance, h.publisher)
	fixedTime := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	h.uc.now = func() time.Time { return fixedTime }
	h.uc.newAuthID = func() (string, error) { return "ABC123", nil }
	h.uc.newCorrID = func() string { return testCorrelationID }
	return h
}

func TestAuthorizeApproved(t *testing.T) {
	h := newHarness()
	fixedTime := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

	result, err := h.uc.Authorize(context.Background(), validAuthorizeInput())

	require.NoError(t, err)
	assert.Equal(t, ports.AuthorizeResult{AuthorizationIDResponse: "ABC123", ResponseCode: "00"}, result)
	assert.Equal(t, []string{"exists", "pin", "fraud", "card", "balance", "tx", "insert", "publish"}, *h.calls)
	require.Len(t, h.repo.committed, 1)
	saved := h.repo.committed[0]
	assert.Equal(t, "ABC123", saved.AuthorizationIDResponse)
	assert.Equal(t, "00", saved.ResponseCode)
	assert.Equal(t, fixedTime, saved.CreatedAt)
	assert.Equal(t, time.UTC, saved.CreatedAt.Location())
	assert.Equal(t, "0100", saved.MTI)
	assert.Equal(t, "4111111111111111", saved.PAN)
	assert.Equal(t, int64(1234), saved.TransactionAmount)
	assert.Equal(t, "003000", saved.ProcessingCode)

	require.Len(t, h.publisher.published, 1)
	assert.Equal(t, saved, h.publisher.published[0])
	require.Len(t, h.publisher.metas, 1)
	assert.Equal(t, ports.RequestMetadata{CID: "cid-123", Tenant: "TN-12345678"}, h.publisher.metas[0])

	assert.Equal(t, ports.RequestMetadata{CID: "cid-123", Tenant: "TN-12345678"}, h.pin.gotMeta)
	assert.Equal(t, ports.RequestMetadata{CID: "cid-123", Tenant: "TN-12345678"}, h.fraud.gotMeta)
	assert.Equal(t, ports.RequestMetadata{CID: "cid-123", Tenant: "TN-12345678"}, h.card.gotMeta)
	assert.Equal(t, ports.RequestMetadata{CID: "cid-123", Tenant: "TN-12345678"}, h.balance.gotMeta)
	assert.Equal(t, "4111111111111111", h.card.gotPan)
	assert.Equal(t, ports.BalanceBlockRequest{
		CorrelationID:  testCorrelationID,
		ProcessingCode: "003000",
		AccountID:      testAccountID,
		OrgID:          "TN-12345678",
		Amount:         "12.34",
	}, h.balance.gotReq)
}

func TestAuthorizeMerchantReturnUsesAuthorizationFlow(t *testing.T) {
	h := newHarness()
	input := validAuthorizeInput()
	input.ProcessingCode = "200000"

	result, err := h.uc.Authorize(context.Background(), input)

	require.NoError(t, err)
	assert.Equal(t, ports.AuthorizeResult{AuthorizationIDResponse: "ABC123", ResponseCode: "00"}, result)
	assert.Equal(t, []string{"exists", "pin", "fraud", "card", "balance", "tx", "insert", "publish"}, *h.calls)
	require.Len(t, h.repo.committed, 1)
	saved := h.repo.committed[0]
	assert.Equal(t, "0100", saved.MTI)
	assert.Equal(t, "200000", saved.ProcessingCode)
	assert.Equal(t, int64(1234), saved.TransactionAmount)
	assert.Equal(t, ports.BalanceBlockRequest{
		CorrelationID:  testCorrelationID,
		ProcessingCode: "200000",
		AccountID:      testAccountID,
		OrgID:          "TN-12345678",
		Amount:         "12.34",
	}, h.balance.gotReq)
}

func TestAuthorizeReversalApproved(t *testing.T) {
	h := newHarness()
	h.repo.originalSet = true
	h.repo.originalExists = true
	input := validAuthorizeInput()
	input.MTI = domain.MTIReversal

	result, err := h.uc.Authorize(context.Background(), input)

	require.NoError(t, err)
	assert.Equal(t, ports.AuthorizeResult{AuthorizationIDResponse: "ABC123", ResponseCode: "00"}, result)
	assert.Equal(t, []string{"exists", "exists", "card", "balance", "tx", "insert", "publish"}, *h.calls)
	require.Len(t, h.repo.queriedKeys, 2)
	assert.Equal(t, domain.MTIReversal, h.repo.queriedKeys[0].MTI)
	assert.Equal(t, domain.MTIAuthorization, h.repo.queriedKeys[1].MTI)
	assert.Equal(t, input.RRN, h.repo.queriedKeys[1].RRN)
	assert.Equal(t, input.STAN, h.repo.queriedKeys[1].STAN)
	assert.Equal(t, input.TerminalID, h.repo.queriedKeys[1].TerminalID)
	assert.Equal(t, input.MerchantID, h.repo.queriedKeys[1].MerchantID)

	require.Len(t, h.repo.committed, 1)
	saved := h.repo.committed[0]
	assert.Equal(t, domain.MTIReversal, saved.MTI)
	assert.Equal(t, "ABC123", saved.AuthorizationIDResponse)
	assert.Equal(t, "00", saved.ResponseCode)

	require.Len(t, h.publisher.published, 1)
	assert.Equal(t, domain.MTIReversal, h.publisher.published[0].MTI)
	assert.Equal(t, ports.RequestMetadata{CID: "cid-123", Tenant: "TN-12345678"}, h.publisher.metas[0])
	assert.Equal(t, ports.BalanceBlockRequest{
		CorrelationID:  testCorrelationID,
		ProcessingCode: "003000",
		AccountID:      testAccountID,
		OrgID:          "TN-12345678",
		Amount:         "12.34",
		Reversal:       true,
	}, h.balance.gotReq)
	assert.Equal(t, ports.RequestMetadata{CID: "cid-123", Tenant: "TN-12345678"}, h.card.gotMeta)
	assert.Equal(t, ports.RequestMetadata{CID: "cid-123", Tenant: "TN-12345678"}, h.balance.gotMeta)
}

func TestAuthorizeReversalRefusals(t *testing.T) {
	t.Run("original not found", func(t *testing.T) {
		h := newHarness()
		h.repo.originalSet = true
		h.repo.originalExists = false
		input := validAuthorizeInput()
		input.MTI = domain.MTIReversal

		result, err := h.uc.Authorize(context.Background(), input)

		require.NoError(t, err)
		assert.Equal(t, ports.AuthorizeResult{ResponseCode: "05"}, result)
		assert.Equal(t, []string{"exists", "exists"}, *h.calls)
		assert.Empty(t, h.repo.committed)
		assert.Empty(t, h.publisher.published)
	})

	t.Run("duplicate reversal", func(t *testing.T) {
		h := newHarness()
		h.repo.reversalExists = true
		input := validAuthorizeInput()
		input.MTI = domain.MTIReversal

		result, err := h.uc.Authorize(context.Background(), input)

		require.NoError(t, err)
		assert.Equal(t, ports.AuthorizeResult{ResponseCode: "94"}, result)
		assert.Equal(t, []string{"exists"}, *h.calls)
		assert.Empty(t, h.repo.committed)
		assert.Empty(t, h.publisher.published)
	})

	t.Run("card not found", func(t *testing.T) {
		h := newHarness()
		h.repo.originalSet = true
		h.repo.originalExists = true
		h.card.err = domain.ErrCardNotFound
		input := validAuthorizeInput()
		input.MTI = domain.MTIReversal

		result, err := h.uc.Authorize(context.Background(), input)

		require.NoError(t, err)
		assert.Equal(t, ports.AuthorizeResult{ResponseCode: "05"}, result)
		assert.Equal(t, []string{"exists", "exists", "card"}, *h.calls)
		assert.Empty(t, h.repo.committed)
		assert.Empty(t, h.publisher.published)
	})

	t.Run("insufficient blocked balance", func(t *testing.T) {
		h := newHarness()
		h.repo.originalSet = true
		h.repo.originalExists = true
		h.balance.err = domain.ErrInsufficientBalance
		input := validAuthorizeInput()
		input.MTI = domain.MTIReversal

		result, err := h.uc.Authorize(context.Background(), input)

		require.NoError(t, err)
		assert.Equal(t, ports.AuthorizeResult{ResponseCode: "51"}, result)
		assert.Equal(t, []string{"exists", "exists", "card", "balance"}, *h.calls)
		assert.Empty(t, h.repo.committed)
		assert.Empty(t, h.publisher.published)
	})
}

func TestAuthorizeReversalFailures(t *testing.T) {
	t.Run("original lookup database error", func(t *testing.T) {
		h := newHarness()
		h.repo.originalSet = true
		h.repo.existsErr = errors.New("db down")
		input := validAuthorizeInput()
		input.MTI = domain.MTIReversal

		result, err := h.uc.Authorize(context.Background(), input)

		require.Error(t, err)
		assert.ErrorIs(t, err, domain.ErrInternal)
		assert.Equal(t, ports.AuthorizeResult{}, result)
		assert.Equal(t, []string{"exists"}, *h.calls)
	})

	t.Run("reversal card integration failure", func(t *testing.T) {
		h := newHarness()
		h.repo.originalSet = true
		h.repo.originalExists = true
		h.card.err = domain.ErrDependencyTimeout
		input := validAuthorizeInput()
		input.MTI = domain.MTIReversal

		result, err := h.uc.Authorize(context.Background(), input)

		require.Error(t, err)
		assert.ErrorIs(t, err, domain.ErrDependencyTimeout)
		assert.Equal(t, ports.AuthorizeResult{}, result)
		assert.Equal(t, []string{"exists", "exists", "card"}, *h.calls)
	})

	t.Run("reversal balance integration failure", func(t *testing.T) {
		h := newHarness()
		h.repo.originalSet = true
		h.repo.originalExists = true
		h.balance.err = domain.ErrDependencyUnavailable
		input := validAuthorizeInput()
		input.MTI = domain.MTIReversal

		result, err := h.uc.Authorize(context.Background(), input)

		require.Error(t, err)
		assert.ErrorIs(t, err, domain.ErrDependencyUnavailable)
		assert.Equal(t, ports.AuthorizeResult{}, result)
		assert.Equal(t, []string{"exists", "exists", "card", "balance"}, *h.calls)
	})

	t.Run("reversal insert race", func(t *testing.T) {
		h := newHarness()
		h.repo.originalSet = true
		h.repo.originalExists = true
		h.repo.insertErr = domain.ErrDuplicate
		input := validAuthorizeInput()
		input.MTI = domain.MTIReversal

		result, err := h.uc.Authorize(context.Background(), input)

		require.NoError(t, err)
		assert.Equal(t, ports.AuthorizeResult{ResponseCode: "94"}, result)
		assert.Equal(t, []string{"exists", "exists", "card", "balance", "tx", "insert"}, *h.calls)
		assert.True(t, h.repo.rolledBack)
		assert.Empty(t, h.repo.committed)
		assert.Empty(t, h.publisher.published)
	})
}

func TestAuthorizeValidationFailureHasNoSideEffects(t *testing.T) {
	h := newHarness()
	input := validAuthorizeInput()
	input.PAN = ""

	result, err := h.uc.Authorize(context.Background(), input)

	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrValidation)
	var verr *domain.ValidationError
	require.True(t, errors.As(err, &verr))
	assert.Equal(t, "pan", verr.Field)
	assert.Equal(t, ports.AuthorizeResult{}, result)
	assert.Empty(t, *h.calls)
	assert.Empty(t, h.repo.committed)
	assert.Empty(t, h.publisher.published)
}

func TestAuthorizeBusinessRefusals(t *testing.T) {
	tests := []struct {
		name      string
		configure func(*testHarness)
		wantCode  string
		wantCalls []string
	}{
		{
			name:      "invalid pin",
			configure: func(h *testHarness) { h.pin.approved = false },
			wantCode:  "55",
			wantCalls: []string{"exists", "pin"},
		},
		{
			name:      "fraud denied",
			configure: func(h *testHarness) { h.fraud.approved = false },
			wantCode:  "05",
			wantCalls: []string{"exists", "pin", "fraud"},
		},
		{
			name:      "card not found",
			configure: func(h *testHarness) { h.card.err = domain.ErrCardNotFound },
			wantCode:  "05",
			wantCalls: []string{"exists", "pin", "fraud", "card"},
		},
		{
			name:      "insufficient balance",
			configure: func(h *testHarness) { h.balance.err = domain.ErrInsufficientBalance },
			wantCode:  "51",
			wantCalls: []string{"exists", "pin", "fraud", "card", "balance"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness()
			tt.configure(h)

			result, err := h.uc.Authorize(context.Background(), validAuthorizeInput())

			require.NoError(t, err)
			assert.Equal(t, ports.AuthorizeResult{ResponseCode: tt.wantCode}, result)
			assert.Equal(t, tt.wantCalls, *h.calls)
			assert.Empty(t, h.repo.committed)
			assert.Empty(t, h.publisher.published)
		})
	}
}

func TestAuthorizeDuplicate(t *testing.T) {
	t.Run("pre-existing duplicate skips integrations", func(t *testing.T) {
		h := newHarness()
		h.repo.exists = true

		result, err := h.uc.Authorize(context.Background(), validAuthorizeInput())

		require.NoError(t, err)
		assert.Equal(t, ports.AuthorizeResult{ResponseCode: "94"}, result)
		assert.Equal(t, []string{"exists"}, *h.calls)
		assert.Empty(t, h.repo.committed)
		assert.Empty(t, h.publisher.published)
	})

	t.Run("unique key race on insert", func(t *testing.T) {
		h := newHarness()
		h.repo.insertErr = domain.ErrDuplicate

		result, err := h.uc.Authorize(context.Background(), validAuthorizeInput())

		require.NoError(t, err)
		assert.Equal(t, ports.AuthorizeResult{ResponseCode: "94"}, result)
		assert.Equal(t, []string{"exists", "pin", "fraud", "card", "balance", "tx", "insert"}, *h.calls)
		assert.True(t, h.repo.rolledBack)
		assert.Empty(t, h.repo.committed)
		assert.Empty(t, h.publisher.published)
	})
}

func TestAuthorizeRefusalAllowsRetry(t *testing.T) {
	h := newHarness()
	h.pin.approved = false

	first, err := h.uc.Authorize(context.Background(), validAuthorizeInput())
	require.NoError(t, err)
	assert.Equal(t, ports.AuthorizeResult{ResponseCode: "55"}, first)
	assert.Empty(t, h.repo.committed)

	h.pin.approved = true
	second, err := h.uc.Authorize(context.Background(), validAuthorizeInput())
	require.NoError(t, err)
	assert.Equal(t, ports.AuthorizeResult{AuthorizationIDResponse: "ABC123", ResponseCode: "00"}, second)
	require.Len(t, h.repo.committed, 1)
	require.Len(t, h.publisher.published, 1)
}

func TestAuthorizeIntegrationFailureMapping(t *testing.T) {
	services := []string{"pin", "fraud", "card", "balance"}
	failures := []struct {
		name string
		err  error
		want error
	}{
		{"timeout", domain.ErrDependencyTimeout, domain.ErrDependencyTimeout},
		{"unavailable", domain.ErrDependencyUnavailable, domain.ErrDependencyUnavailable},
		{"invalid response", domain.ErrInvalidDependencyResponse, domain.ErrInvalidDependencyResponse},
	}

	for _, service := range services {
		for _, failure := range failures {
			t.Run(service+" "+failure.name, func(t *testing.T) {
				h := newHarness()
				switch service {
				case "pin":
					h.pin.err = failure.err
				case "fraud":
					h.fraud.err = failure.err
				case "card":
					h.card.err = failure.err
				case "balance":
					h.balance.err = failure.err
				}

				result, err := h.uc.Authorize(context.Background(), validAuthorizeInput())

				require.Error(t, err)
				assert.ErrorIs(t, err, failure.want)
				assert.Equal(t, ports.AuthorizeResult{}, result)
				assert.Empty(t, h.repo.committed)
				assert.Empty(t, h.publisher.published)
				assert.False(t, h.repo.rolledBack)
			})
		}
	}
}

func TestAuthorizeInternalFailures(t *testing.T) {
	t.Run("duplicate check database error", func(t *testing.T) {
		h := newHarness()
		h.repo.existsErr = errors.New("db down")

		result, err := h.uc.Authorize(context.Background(), validAuthorizeInput())

		require.Error(t, err)
		assert.ErrorIs(t, err, domain.ErrInternal)
		assert.Equal(t, ports.AuthorizeResult{}, result)
		assert.Equal(t, []string{"exists"}, *h.calls)
		assert.Empty(t, h.repo.committed)
		assert.Empty(t, h.publisher.published)
	})

	t.Run("id generation error", func(t *testing.T) {
		h := newHarness()
		h.uc.newAuthID = func() (string, error) { return "", errors.New("rand failed") }

		result, err := h.uc.Authorize(context.Background(), validAuthorizeInput())

		require.Error(t, err)
		assert.ErrorIs(t, err, domain.ErrInternal)
		assert.Equal(t, ports.AuthorizeResult{}, result)
		assert.Equal(t, []string{"exists", "pin", "fraud", "card", "balance"}, *h.calls)
		assert.Empty(t, h.repo.committed)
		assert.Empty(t, h.publisher.published)
	})

	t.Run("insert database error", func(t *testing.T) {
		h := newHarness()
		h.repo.insertErr = errors.New("insert failed")

		result, err := h.uc.Authorize(context.Background(), validAuthorizeInput())

		require.Error(t, err)
		assert.ErrorIs(t, err, domain.ErrInternal)
		assert.Equal(t, ports.AuthorizeResult{}, result)
		assert.True(t, h.repo.rolledBack)
		assert.Empty(t, h.repo.committed)
		assert.Empty(t, h.publisher.published)
	})

	t.Run("commit error", func(t *testing.T) {
		h := newHarness()
		h.repo.commitErr = errors.New("commit failed")

		result, err := h.uc.Authorize(context.Background(), validAuthorizeInput())

		require.Error(t, err)
		assert.ErrorIs(t, err, domain.ErrInternal)
		assert.Equal(t, ports.AuthorizeResult{}, result)
		assert.True(t, h.repo.rolledBack)
		assert.Empty(t, h.repo.committed)
	})
}

func TestAuthorizeSNSPublishFailureRollsBack(t *testing.T) {
	h := newHarness()
	h.publisher.err = errors.New("sns down")

	result, err := h.uc.Authorize(context.Background(), validAuthorizeInput())

	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrDependencyUnavailable)
	assert.Equal(t, ports.AuthorizeResult{}, result)
	assert.True(t, h.repo.rolledBack)
	assert.Empty(t, h.repo.committed)
	assert.Empty(t, h.publisher.published)
}

func TestAuthorizeDeadlineExceeded(t *testing.T) {
	t.Run("cancelled before any external call", func(t *testing.T) {
		h := newHarness()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		result, err := h.uc.Authorize(ctx, validAuthorizeInput())

		require.Error(t, err)
		assert.ErrorIs(t, err, domain.ErrDependencyTimeout)
		assert.Equal(t, ports.AuthorizeResult{}, result)
		assert.Empty(t, *h.calls)
		assert.Empty(t, h.repo.committed)
		assert.Empty(t, h.publisher.published)
	})

	t.Run("deadline during external call stops flow", func(t *testing.T) {
		h := newHarness()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		h.pin.onCall = func(context.Context) (bool, error) {
			cancel()
			return false, domain.ErrDependencyTimeout
		}

		result, err := h.uc.Authorize(ctx, validAuthorizeInput())

		require.Error(t, err)
		assert.ErrorIs(t, err, domain.ErrDependencyTimeout)
		assert.Equal(t, ports.AuthorizeResult{}, result)
		assert.Equal(t, []string{"exists", "pin"}, *h.calls)
		assert.Empty(t, h.repo.committed)
		assert.Empty(t, h.publisher.published)
	})

	t.Run("deadline during SNS publish rolls back", func(t *testing.T) {
		h := newHarness()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		h.publisher.onCall = func(context.Context, domain.Authorization) error {
			cancel()
			return domain.ErrDependencyTimeout
		}

		result, err := h.uc.Authorize(ctx, validAuthorizeInput())

		require.Error(t, err)
		assert.ErrorIs(t, err, domain.ErrDependencyTimeout)
		assert.Equal(t, ports.AuthorizeResult{}, result)
		assert.True(t, h.repo.rolledBack)
		assert.Empty(t, h.repo.committed)
		assert.Empty(t, h.publisher.published)
	})
}
