// Package config holds the admin service settings (key "admin" in configs/server*.yaml).
package config

import (
	"time"

	"github.com/thor0155/go-framework/config"
)

type Config struct {
	Issuer     string        `mapstructure:"issuer"`
	AccessTTL  time.Duration `mapstructure:"accessTTL"`
	RefreshTTL time.Duration `mapstructure:"refreshTTL"`

	JWTPrivateKeyFile string `mapstructure:"jwtPrivateKeyFile"`
	JWTPublicKeyFile  string `mapstructure:"jwtPublicKeyFile"`
	TOTPKeyFile       string `mapstructure:"totpKeyFile"`
	TOTPIssuer        string `mapstructure:"totpIssuer"`

	// LoginTokenTTL bounds the step between the password and the TOTP code
	// (or the TOTP enrollment of a first login).
	LoginTokenTTL    time.Duration `mapstructure:"loginTokenTTL"`
	MaxCodeAttempts  int64         `mapstructure:"maxCodeAttempts"`
	LoginMaxFailures uint32        `mapstructure:"loginMaxFailures"`
	LockDuration     time.Duration `mapstructure:"lockDuration"`

	// CookieSecure marks the refresh token cookie Secure (HTTPS only). Off
	// only for a stack served over plain HTTP.
	CookieSecure bool `mapstructure:"cookieSecure"`
	// RateLimitMultiplier scales every per-IP rate limit (1 = production values).
	RateLimitMultiplier int64 `mapstructure:"rateLimitMultiplier"`
}

func NewConfig(helper config.ConfigHelper) (*Config, error) {
	cfg := Config{
		Issuer:              "slotdemo-admin",
		AccessTTL:           15 * time.Minute,
		RefreshTTL:          12 * time.Hour,
		TOTPIssuer:          "SlotDemo Admin",
		LoginTokenTTL:       5 * time.Minute,
		MaxCodeAttempts:     5,
		LoginMaxFailures:    5,
		LockDuration:        15 * time.Minute,
		CookieSecure:        true,
		RateLimitMultiplier: 1,
	}
	if err := helper.UnmarshalKey("admin", &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
