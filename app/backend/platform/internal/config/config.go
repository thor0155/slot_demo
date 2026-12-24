// Package config holds the platform service settings (key "platform" in configs/server*.yaml).
package config

import (
	"time"
	_ "time/tzdata" // the report timezone, in images without a zone database

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/config"
)

// CreditCents is the number of cents in one credit: all money is stored in cents.
const CreditCents = 100

type Config struct {
	// Player tokens are issued by auth and verified here with its public key.
	AuthIssuer        string `mapstructure:"authIssuer"`
	JWTPublicKeyFile  string `mapstructure:"jwtPublicKeyFile"`
	InternalTokenFile string `mapstructure:"internalTokenFile"`
	// ProviderSecretKeyFile seals the providers' API secrets at rest.
	ProviderSecretKeyFile string `mapstructure:"providerSecretKeyFile"`

	// SignupBonus is credited when a player's wallet is created, in credits.
	SignupBonus    int64         `mapstructure:"signupBonus"`
	OutboxInterval time.Duration `mapstructure:"outboxInterval"`

	// Balance callbacks to providers: how often due ones are looked for, how
	// long one attempt may take, and how long one is retried before it is
	// marked failed.
	CallbackInterval time.Duration `mapstructure:"callbackInterval"`
	CallbackTimeout  time.Duration `mapstructure:"callbackTimeout"`
	CallbackMaxAge   time.Duration `mapstructure:"callbackMaxAge"`

	// The gaming reports (docs/12-accounting.md): days run midnight to
	// midnight in ReportTimezone; open days are rebuilt every
	// ReportInterval, and a day closes once ReportCloseAfter has passed
	// since it ended.
	ReportTimezone   string        `mapstructure:"reportTimezone"`
	ReportInterval   time.Duration `mapstructure:"reportInterval"`
	ReportCloseAfter time.Duration `mapstructure:"reportCloseAfter"`

	// RateLimitMultiplier scales every rate limit (1 = production values).
	RateLimitMultiplier int64 `mapstructure:"rateLimitMultiplier"`
}

// Location is the report timezone.
func (c *Config) Location() *time.Location {
	loc, _ := time.LoadLocation(c.ReportTimezone) // checked by NewConfig
	return loc
}

func NewConfig(helper config.ConfigHelper) (*Config, error) {
	cfg := Config{
		AuthIssuer:       "slotdemo-auth",
		SignupBonus:      10000,
		OutboxInterval:   500 * time.Millisecond,
		CallbackInterval: time.Second,
		CallbackTimeout:  10 * time.Second,
		CallbackMaxAge:   24 * time.Hour,
		ReportTimezone:   "Asia/Taipei",
		ReportInterval:   5 * time.Minute,
		ReportCloseAfter: time.Hour,

		RateLimitMultiplier: 1,
	}
	if err := helper.UnmarshalKey("platform", &cfg); err != nil {
		return nil, err
	}
	if _, err := time.LoadLocation(cfg.ReportTimezone); err != nil {
		return nil, errors.Wrapf(err, "platform.reportTimezone %q", cfg.ReportTimezone)
	}
	if cfg.ReportInterval <= 0 {
		return nil, errors.Errorf("platform.reportInterval must be positive, got %s", cfg.ReportInterval)
	}
	if cfg.ReportCloseAfter < 0 {
		return nil, errors.Errorf("platform.reportCloseAfter must not be negative, got %s", cfg.ReportCloseAfter)
	}
	return &cfg, nil
}
