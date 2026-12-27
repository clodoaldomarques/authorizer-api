package config

import (
	"fmt"
	"sync"
	"time"

	"github.com/clodoaldomarques/core-sdk/pkg/env"
)

const defaultIntegrationTimeout = 500 * time.Millisecond

// Config agrupa o ambiente de authorizer-api. Valores são lidos uma vez no
// primeiro New(); opções permitem sobrescrever em testes.
type Config struct {
	AppPort            int
	MySqlDBHost        string
	MySqlDBPort        string
	MysqlDBName        string
	MySqlDBUser        string
	MySqlDBPass        string
	AwsAddress         string
	AwsRegion          string
	AwsAccessKeyID     string
	AwsSecretAccessKey string
	SNSTopicARN        string

	AuthServiceURL     string
	AntifraudURL       string
	CardAPIURL         string
	BalancesAPIURL     string
	AuthServiceTimeout time.Duration
	AntifraudTimeout   time.Duration
	CardAPITimeout     time.Duration
	BalancesAPITimeout time.Duration
}

type Option func(*Config)

var (
	singleton sync.Once
	instance  *Config
)

func New(options ...Option) *Config {
	singleton.Do(func() {
		instance = &Config{
			AppPort:            env.GetInt("APP_PORT", 5001),
			MySqlDBHost:        env.GetString("MYSQL_HOST", ""),
			MySqlDBPort:        env.GetString("MYSQL_PORT", ""),
			MysqlDBName:        env.GetString("MYSQL_DATABASE", ""),
			MySqlDBUser:        env.GetString("MYSQL_USER", ""),
			MySqlDBPass:        env.GetString("MYSQL_PASSWORD", ""),
			AwsAddress:         env.GetString("AWS_ADDRESS", ""),
			AwsRegion:          env.GetString("AWS_REGION", ""),
			AwsAccessKeyID:     env.GetString("AWS_ACCESS_KEY_ID", ""),
			AwsSecretAccessKey: env.GetString("AWS_SECRET_ACCESS_KEY", ""),
			SNSTopicARN:        env.GetString("SNS_TOPIC_ARN", ""),
			AuthServiceURL:     env.GetString("AUTH_SERVICE_URL", ""),
			AntifraudURL:       env.GetString("ANTIFRAUD_URL", ""),
			CardAPIURL:         env.GetString("CARD_API_URL", ""),
			BalancesAPIURL:     env.GetString("BALANCES_API_URL", ""),
			AuthServiceTimeout: getDuration("AUTH_SERVICE_TIMEOUT", defaultIntegrationTimeout),
			AntifraudTimeout:   getDuration("ANTIFRAUD_TIMEOUT", defaultIntegrationTimeout),
			CardAPITimeout:     getDuration("CARD_API_TIMEOUT", defaultIntegrationTimeout),
			BalancesAPITimeout: getDuration("BALANCES_API_TIMEOUT", defaultIntegrationTimeout),
		}
	})

	for _, opt := range options {
		opt(instance)
	}

	return instance
}

func getDuration(key string, def time.Duration) time.Duration {
	value := env.GetString(key, "")
	if value == "" {
		return def
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return def
	}
	return parsed
}

func WithAppPort(value int) Option {
	return func(c *Config) {
		c.AppPort = value
	}
}

func WithMySqlDBHost(value string) Option {
	return func(c *Config) {
		c.MySqlDBHost = value
	}
}

func WithMySqlDBPort(value string) Option {
	return func(c *Config) {
		c.MySqlDBPort = value
	}
}

func WithMysqlDBName(value string) Option {
	return func(c *Config) {
		c.MysqlDBName = value
	}
}

func WithMySqlDBUser(value string) Option {
	return func(c *Config) {
		c.MySqlDBUser = value
	}
}

func WithMySqlDBPass(value string) Option {
	return func(c *Config) {
		c.MySqlDBPass = value
	}
}

func WithAwsAddress(value string) Option {
	return func(c *Config) {
		c.AwsAddress = value
	}
}

func WithAwsRegion(value string) Option {
	return func(c *Config) {
		c.AwsRegion = value
	}
}

func WithAwsAccessKeyID(value string) Option {
	return func(c *Config) {
		c.AwsAccessKeyID = value
	}
}

func WithAwsSecretAccessKey(value string) Option {
	return func(c *Config) {
		c.AwsSecretAccessKey = value
	}
}

func WithSNSTopicARN(value string) Option {
	return func(c *Config) {
		c.SNSTopicARN = value
	}
}

func WithAuthServiceURL(value string) Option {
	return func(c *Config) {
		c.AuthServiceURL = value
	}
}

func WithAntifraudURL(value string) Option {
	return func(c *Config) {
		c.AntifraudURL = value
	}
}

func WithCardAPIURL(value string) Option {
	return func(c *Config) {
		c.CardAPIURL = value
	}
}

func WithBalancesAPIURL(value string) Option {
	return func(c *Config) {
		c.BalancesAPIURL = value
	}
}

func WithAuthServiceTimeout(value time.Duration) Option {
	return func(c *Config) {
		c.AuthServiceTimeout = value
	}
}

func WithAntifraudTimeout(value time.Duration) Option {
	return func(c *Config) {
		c.AntifraudTimeout = value
	}
}

func WithCardAPITimeout(value time.Duration) Option {
	return func(c *Config) {
		c.CardAPITimeout = value
	}
}

func WithBalancesAPITimeout(value time.Duration) Option {
	return func(c *Config) {
		c.BalancesAPITimeout = value
	}
}

func (c Config) Region() string          { return c.AwsRegion }
func (c Config) Address() string         { return c.AwsAddress }
func (c Config) AccessKeyID() string     { return c.AwsAccessKeyID }
func (c Config) SecretAccessKey() string { return c.AwsSecretAccessKey }

func (c Config) TopicARN() string { return c.SNSTopicARN }

func (c Config) AuthURL() string                { return c.AuthServiceURL }
func (c Config) FraudURL() string               { return c.AntifraudURL }
func (c Config) CardURL() string                { return c.CardAPIURL }
func (c Config) BalancesURL() string            { return c.BalancesAPIURL }
func (c Config) AuthTimeout() time.Duration     { return c.AuthServiceTimeout }
func (c Config) FraudTimeout() time.Duration    { return c.AntifraudTimeout }
func (c Config) CardTimeout() time.Duration     { return c.CardAPITimeout }
func (c Config) BalancesTimeout() time.Duration { return c.BalancesAPITimeout }

func (c Config) GetMySQLConnectionString() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8&parseTime=True&loc=UTC",
		c.MySqlDBUser,
		c.MySqlDBPass,
		c.MySqlDBHost,
		c.MySqlDBPort,
		c.MysqlDBName,
	)
}
