package main

import (
	"context"
	"testing"
	"time"

	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/domain"
	"github.com/clodoaldomarques/authorizer-api/internal/core/authorizer/ports"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNoopAuthenticatorApprovesWithoutError(t *testing.T) {
	amount := decimal.RequireFromString("10.50")
	auth := domain.Authorization{
		ID:               "1111",
		Entity:           "transaction",
		Amount:           &amount,
		AmountSettlement: &amount,
		Timestamp:        time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC),
		ProcessingCode:   "003000",
	}

	approved, err := noopAuthenticator{}.Authenticate(context.Background(), auth, ports.RequestMetadata{
		CID:    "cid-1",
		Tenant: "TN-12345678",
	})

	require.NoError(t, err)
	assert.True(t, approved)
}

func TestNoopAuthenticatorImplementsPort(t *testing.T) {
	var authenticator ports.Authenticator = noopAuthenticator{}

	approved, err := authenticator.Authenticate(context.Background(), domain.Authorization{}, ports.RequestMetadata{})

	require.NoError(t, err)
	assert.True(t, approved)
}
