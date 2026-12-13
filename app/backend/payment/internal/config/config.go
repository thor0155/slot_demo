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
	// MockAPIURL is where payment reaches the mock provider's API (its order
	// query): this service itself, as the provider is simulated here.
	MockAPIURL string `mapstructure:"mockAPIURL"`
	// QueryTimeout bounds one order query to the provider.
	QueryTimeout time.Duration `mapstructure:"queryTimeout"`

	// DepositLimits are the platform's limits on a player's deposits, in the
	// (simulated) currency; a player may set lower ones of their own.
	DepositLimits Limits `mapstructure:"depositLimits"`
	// LimitIncreaseDelay is how long a player's looser limit waits before it
	// applies; a stricter one applies at once.
	LimitIncreaseDelay time.Duration `mapstructure:"limitIncreaseDelay"`

	OrderTTL       time.Duration `mapstructure:"orderTTL"`
	CreditInterval time.Duration `mapstructure:"creditInterval"`
	CreditTimeout  time.Duration `mapstructure:"creditTimeout"`
	Packs          []Pack        `mapstructure:"packs"`

	// RateLimitMultiplier scales every rate limit (1 = production values).
	RateLimitMultiplier int64 `mapstructure:"rateLimitMultiplier"`
}

// Limits are deposit limits over rolling windows: the last 24 hours, 7 days
// and 30 days.
type Limits struct {
	Daily   int64 `mapstructure:"daily"`
	Weekly  int64 `mapstructure:"weekly"`
	Monthly int64 `mapstructure:"monthly"`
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
		MockAPIURL:          "http://localhost:8080",
		QueryTimeout:        5 * time.Second,
		DepositLimits:       Limits{Daily: 10000, Weekly: 30000, Monthly: 60000},
		LimitIncreaseDelay:  24 * time.Hour,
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
