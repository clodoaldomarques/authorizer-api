package config

import (
	"fmt"
	"github.com/clodoaldomarques/core-sdk/pkg/env"
	"sync"
)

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
		}
	})

	for _, opt := range options {
		opt(instance)
	}

	return instance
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

func (c Config) Region() string          { return c.AwsRegion }
func (c Config) Address() string         { return c.AwsAddress }
func (c Config) AccessKeyID() string     { return c.AwsAccessKeyID }
func (c Config) SecretAccessKey() string { return c.AwsSecretAccessKey }

func (c Config) TopicARN() string { return c.SNSTopicARN }

func (c Config) GetMySQLConnectionString() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8&parseTime=True&loc=Local",
		c.MySqlDBUser,
		c.MySqlDBPass,
		c.MySqlDBHost,
		c.MySqlDBPort,
		c.MysqlDBName,
	)
}
