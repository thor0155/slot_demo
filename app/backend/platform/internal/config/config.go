// Package config holds the platform service settings (key "platform" in configs/server*.yaml).
package config

import (
	"time"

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
}

func NewConfig(helper config.ConfigHelper) (*Config, error) {
	cfg := Config{
		AuthIssuer:       "slotdemo-auth",
		SignupBonus:      10000,
		OutboxInterval:   500 * time.Millisecond,
		CallbackInterval: time.Second,
		CallbackTimeout:  10 * time.Second,
		CallbackMaxAge:   24 * time.Hour,
	}
	if err := helper.UnmarshalKey("platform", &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
