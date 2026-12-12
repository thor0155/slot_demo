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

	// Game sessions: after a launch, game signs its own session token with
	// this key (docs/11-platform-web.md).
	SessionKeyFile string        `mapstructure:"sessionKeyFile"`
	SessionIssuer  string        `mapstructure:"sessionIssuer"`
	SessionTTL     time.Duration `mapstructure:"sessionTTL"`

	// Default bet options until an admin stores settings, in credits.
	Bets []int64 `mapstructure:"bets"`

	// Platform owns the wallets: game debits bets and credits wins there.
	PlatformInternalURL string        `mapstructure:"platformInternalURL"`
	PlatformTimeout     time.Duration `mapstructure:"platformTimeout"`
	// RecoveryInterval is how often unfinished rounds are looked for, and
	// RecoveryAge how long a round must have been left before the worker
	// finishes it (longer than a spin can take).
	RecoveryInterval time.Duration `mapstructure:"recoveryInterval"`
	RecoveryAge      time.Duration `mapstructure:"recoveryAge"`

	SpinLockTTL    time.Duration `mapstructure:"spinLockTTL"`
	OutboxInterval time.Duration `mapstructure:"outboxInterval"`

	// RateLimitMultiplier scales every rate limit (1 = production values).
	RateLimitMultiplier int64 `mapstructure:"rateLimitMultiplier"`
}

func NewConfig(helper config.ConfigHelper) (*Config, error) {
	cfg := Config{
		AuthIssuer:          "slotdemo-auth",
		SessionIssuer:       "slotdemo-game",
		SessionTTL:          2 * time.Hour,
		Bets:                []int64{1, 2, 5, 10, 20, 50, 100},
		PlatformInternalURL: "http://platform:8080",
		PlatformTimeout:     3 * time.Second,
		RecoveryInterval:    5 * time.Second,
		RecoveryAge:         30 * time.Second,
		SpinLockTTL:         10 * time.Second,
		OutboxInterval:      500 * time.Millisecond,
		RateLimitMultiplier: 1,
	}
	if err := helper.UnmarshalKey("game", &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
