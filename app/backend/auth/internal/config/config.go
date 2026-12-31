// Package config holds the auth service settings (key "auth" in configs/server*.yaml).
package config

import (
	"time"

	"github.com/thor0155/go-framework/config"
)

type Config struct {
	Issuer     string        `mapstructure:"issuer"`
	AccessTTL  time.Duration `mapstructure:"accessTTL"`
	RefreshTTL time.Duration `mapstructure:"refreshTTL"`
	// SessionMaxAge is how long a sign-in lasts at most, however often its
	// refresh token is rotated (0: no limit). RefreshTTL is the idle limit.
	SessionMaxAge time.Duration `mapstructure:"sessionMaxAge"`

	JWTPrivateKeyFile string `mapstructure:"jwtPrivateKeyFile"`
	JWTPublicKeyFile  string `mapstructure:"jwtPublicKeyFile"`
	TOTPKeyFile       string `mapstructure:"totpKeyFile"`
	TOTPIssuer        string `mapstructure:"totpIssuer"`
	InternalTokenFile string `mapstructure:"internalTokenFile"`

	VerifyCodeTTL    time.Duration `mapstructure:"verifyCodeTTL"`
	ResendCooldown   time.Duration `mapstructure:"resendCooldown"`
	MaxCodeAttempts  int64         `mapstructure:"maxCodeAttempts"`
	MfaTokenTTL      time.Duration `mapstructure:"mfaTokenTTL"`
	LoginMaxFailures uint32        `mapstructure:"loginMaxFailures"`
	LockDuration     time.Duration `mapstructure:"lockDuration"`
	// TOTPReenrollWindow is how long after a recovery-code sign-in the
	// player may replace the authenticator without a code from it.
	TOTPReenrollWindow time.Duration `mapstructure:"totpReenrollWindow"`
	// TOTPResetWait is how long a player's own TOTP reset request waits
	// before it can take effect, for the player to see the mail and cancel.
	TOTPResetWait time.Duration `mapstructure:"totpResetWait"`
	// RateLimitMultiplier scales every per-IP rate limit (1 = production values).
	// Development stacks raise it so repeated test runs are not throttled.
	RateLimitMultiplier int64 `mapstructure:"rateLimitMultiplier"`

	SMTP SMTPConfig `mapstructure:"smtp"`
}

type SMTPConfig struct {
	Host     string        `mapstructure:"host"`
	Port     int           `mapstructure:"port"`
	Username string        `mapstructure:"username"`
	Password string        `mapstructure:"password"`
	From     string        `mapstructure:"from"`
	Timeout  time.Duration `mapstructure:"timeout"`
	// TLS is how the connection is encrypted: mandatory (STARTTLS, or no
	// mail; the default), opportunistic (STARTTLS when offered), implicit
	// (TLS from the start, port 465 as a rule) or none (Mailpit).
	TLS string `mapstructure:"tls"`
}

func NewConfig(helper config.ConfigHelper) (*Config, error) {
	cfg := Config{
		Issuer:              "slotdemo-auth",
		AccessTTL:           15 * time.Minute,
		RefreshTTL:          7 * 24 * time.Hour,
		SessionMaxAge:       30 * 24 * time.Hour,
		TOTPIssuer:          "Spinstack",
		VerifyCodeTTL:       10 * time.Minute,
		ResendCooldown:      60 * time.Second,
		MaxCodeAttempts:     5,
		MfaTokenTTL:         5 * time.Minute,
		LoginMaxFailures:    5,
		LockDuration:        15 * time.Minute,
		TOTPReenrollWindow:  30 * time.Minute,
		TOTPResetWait:       72 * time.Hour,
		RateLimitMultiplier: 1,
		SMTP:                SMTPConfig{Timeout: 10 * time.Second, TLS: "mandatory"},
	}
	if err := helper.UnmarshalKey("auth", &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
