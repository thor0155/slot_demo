// Package config holds the game service settings (key "game" in configs/server*.yaml).
package config

import (
	"time"

	"github.com/thor0155/frameworks/config"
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

	Payment PaymentConfig `mapstructure:"payment"`

	// RateLimitMultiplier scales every rate limit (1 = production values).
	RateLimitMultiplier int64 `mapstructure:"rateLimitMultiplier"`
}

type PaymentConfig struct {
	// PublicBaseURL is where browsers reach this service; the mock checkout
	// page URL is built from it.
	PublicBaseURL  string        `mapstructure:"publicBaseURL"`
	MockSecretFile string        `mapstructure:"mockSecretFile"`
	OrderTTL       time.Duration `mapstructure:"orderTTL"`
	Packs          []Pack        `mapstructure:"packs"`
}

// Pack is a top-up pack: Price in (simulated) TWD, Credits granted.
type Pack struct {
	Code    string `mapstructure:"code" json:"code"`
	Price   int64  `mapstructure:"price" json:"price"`
	Credits int64  `mapstructure:"credits" json:"credits"`
}

func NewConfig(helper config.ConfigHelper) (*Config, error) {
	cfg := Config{
		AuthIssuer:          "slotdemo-auth",
		Bets:                []int64{1, 2, 5, 10, 20, 50, 100},
		SignupBonus:         10000,
		SpinLockTTL:         10 * time.Second,
		OutboxInterval:      500 * time.Millisecond,
		RateLimitMultiplier: 1,
		Payment: PaymentConfig{
			PublicBaseURL: "http://localhost:8082",
			OrderTTL:      30 * time.Minute,
			Packs: []Pack{
				{Code: "pack_100", Price: 100, Credits: 1000},
				{Code: "pack_500", Price: 500, Credits: 5500},
				{Code: "pack_1000", Price: 1000, Credits: 12000},
			},
		},
	}
	if err := helper.UnmarshalKey("game", &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// FindPack returns the pack with the given code.
func (c *PaymentConfig) FindPack(code string) (Pack, bool) {
	for _, p := range c.Packs {
		if p.Code == code {
			return p, true
		}
	}
	return Pack{}, false
}
