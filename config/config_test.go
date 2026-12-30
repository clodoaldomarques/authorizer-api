package config

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func resetSingleton() {
	singleton = sync.Once{}
	instance = nil
}

func clearIntegrationEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"APP_PORT",
		"MYSQL_HOST", "MYSQL_PORT", "MYSQL_DATABASE", "MYSQL_USER", "MYSQL_PASSWORD",
		"AWS_ADDRESS", "AWS_REGION", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "SNS_TOPIC_ARN",
		"ANTIFRAUD_URL", "BALANCES_API_URL",
		"ANTIFRAUD_TIMEOUT", "BALANCES_API_TIMEOUT",
	} {
		t.Setenv(key, "")
	}
	resetSingleton()
	t.Cleanup(resetSingleton)
}

func TestConfigDefaults(t *testing.T) {
	clearIntegrationEnv(t)

	cfg := New()

	assert.Equal(t, 5001, cfg.AppPort)
	assert.Empty(t, cfg.AntifraudURL)
	assert.Empty(t, cfg.BalancesAPIURL)
	assert.Equal(t, 500*time.Millisecond, cfg.AntifraudTimeout)
	assert.Equal(t, 500*time.Millisecond, cfg.BalancesAPITimeout)
	assert.Empty(t, cfg.FraudURL())
	assert.Empty(t, cfg.BalancesURL())
	assert.Equal(t, 500*time.Millisecond, cfg.FraudTimeout())
	assert.Equal(t, 500*time.Millisecond, cfg.BalancesTimeout())
}

func TestConfigReadsIntegrationEnv(t *testing.T) {
	clearIntegrationEnv(t)
	t.Setenv("ANTIFRAUD_URL", "http://antifraud:8080")
	t.Setenv("BALANCES_API_URL", "http://balances:8080")
	t.Setenv("ANTIFRAUD_TIMEOUT", "750ms")
	t.Setenv("BALANCES_API_TIMEOUT", "300ms")

	cfg := New()

	assert.Equal(t, "http://antifraud:8080", cfg.AntifraudURL)
	assert.Equal(t, "http://balances:8080", cfg.BalancesAPIURL)
	assert.Equal(t, 750*time.Millisecond, cfg.AntifraudTimeout)
	assert.Equal(t, 300*time.Millisecond, cfg.BalancesAPITimeout)
}

func TestConfigInvalidDurationFallsBackToDefault(t *testing.T) {
	clearIntegrationEnv(t)
	t.Setenv("ANTIFRAUD_TIMEOUT", "10")
	t.Setenv("BALANCES_API_TIMEOUT", "500")

	cfg := New()

	assert.Equal(t, 500*time.Millisecond, cfg.AntifraudTimeout)
	assert.Equal(t, 500*time.Millisecond, cfg.BalancesAPITimeout)
}

func TestConfigOptions(t *testing.T) {
	clearIntegrationEnv(t)

	cfg := New(
		WithAntifraudURL("http://antifraud"),
		WithBalancesAPIURL("http://balances"),
		WithAntifraudTimeout(200*time.Millisecond),
		WithBalancesAPITimeout(400*time.Millisecond),
	)

	assert.Equal(t, "http://antifraud", cfg.AntifraudURL)
	assert.Equal(t, "http://balances", cfg.BalancesAPIURL)
	assert.Equal(t, 200*time.Millisecond, cfg.AntifraudTimeout)
	assert.Equal(t, 400*time.Millisecond, cfg.BalancesAPITimeout)
}

func TestGetMySQLConnectionStringUsesUTC(t *testing.T) {
	clearIntegrationEnv(t)
	cfg := New(
		WithMySqlDBUser("admin"),
		WithMySqlDBPass("secret"),
		WithMySqlDBHost("mysql"),
		WithMySqlDBPort("3306"),
		WithMysqlDBName("authorizer"),
	)

	dsn := cfg.GetMySQLConnectionString()

	require.Contains(t, dsn, "admin:secret@tcp(mysql:3306)/authorizer")
	assert.Contains(t, dsn, "parseTime=True")
	assert.Contains(t, dsn, "loc=UTC")
}
