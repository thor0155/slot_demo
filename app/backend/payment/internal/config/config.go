// Package config holds the payment service settings (key "payment" in
// configs/server*.yaml).
package config

import (
	"time"

	"github.com/thor0155/go-framework/config"
)

// CreditCents is the number of cents in one credit: all credits are stored
// in cents, as in the platform wallet.
const CreditCents = 100

type Config struct {
	// Player tokens are issued by auth and verified here with its public key.
	AuthIssuer        string `mapstructure:"authIssuer"`
	JWTPublicKeyFile  string `mapstructure:"jwtPublicKeyFile"`
	InternalTokenFile string `mapstructure:"internalTokenFile"`
	MockSecretFile    string `mapstructure:"mockSecretFile"`

	// PublicBaseURL is where browsers reach this service; the mock checkout
	// page URL is built from it.
	PublicBaseURL string `mapstructure:"publicBaseURL"`
	// PlatformInternalURL is the platform service's internal HTTP address,
	// which credits paid orders.
	PlatformInternalURL string `mapstructure:"platformInternalURL"`

	OrderTTL       time.Duration `mapstructure:"orderTTL"`
	CreditInterval time.Duration `mapstructure:"creditInterval"`
	CreditTimeout  time.Duration `mapstructure:"creditTimeout"`
	Packs          []Pack        `mapstructure:"packs"`

	// RateLimitMultiplier scales every rate limit (1 = production values).
	RateLimitMultiplier int64 `mapstructure:"rateLimitMultiplier"`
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
		PublicBaseURL:       "http://localhost:8086",
		PlatformInternalURL: "http://platform:8080",
		OrderTTL:            30 * time.Minute,
		CreditInterval:      2 * time.Second,
		CreditTimeout:       5 * time.Second,
		RateLimitMultiplier: 1,
		Packs: []Pack{
			{Code: "pack_100", Price: 100, Credits: 1000},
			{Code: "pack_500", Price: 500, Credits: 5500},
			{Code: "pack_1000", Price: 1000, Credits: 12000},
		},
	}
	if err := helper.UnmarshalKey("payment", &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// FindPack returns the pack with the given code.
func (c *Config) FindPack(code string) (Pack, bool) {
	for _, p := range c.Packs {
		if p.Code == code {
			return p, true
		}
	}
	return Pack{}, false
}
