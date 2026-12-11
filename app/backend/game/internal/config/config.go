// Package config holds the game service settings (key "game" in configs/server*.yaml).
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

	// Defaults until an admin stores settings: bet options and signup bonus, in credits.
	Bets        []int64 `mapstructure:"bets"`
	SignupBonus int64   `mapstructure:"signupBonus"`

	SpinLockTTL    time.Duration `mapstructure:"spinLockTTL"`
	OutboxInterval time.Duration `mapstructure:"outboxInterval"`

	// RateLimitMultiplier scales every rate limit (1 = production values).
	RateLimitMultiplier int64 `mapstructure:"rateLimitMultiplier"`
}

func NewConfig(helper config.ConfigHelper) (*Config, error) {
	cfg := Config{
		AuthIssuer:          "slotdemo-auth",
		Bets:                []int64{1, 2, 5, 10, 20, 50, 100},
		SignupBonus:         10000,
		SpinLockTTL:         10 * time.Second,
		OutboxInterval:      500 * time.Millisecond,
		RateLimitMultiplier: 1,
	}
	if err := helper.UnmarshalKey("game", &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
