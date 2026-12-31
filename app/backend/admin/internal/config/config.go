// Package config holds the admin service settings (key "admin" in configs/server*.yaml).
package config

import (
	"time"
	_ "time/tzdata" // the report timezone, in images without a zone database

	"github.com/cockroachdb/errors"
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
	// StepUpWindow is how long a fresh TOTP code allows the sensitive
	// actions (docs/04-admin-service.md#step-up).
	StepUpWindow time.Duration `mapstructure:"stepUpWindow"`

	// CookieSecure marks the refresh token cookie Secure (HTTPS only). Off
	// only for a stack served over plain HTTP.
	CookieSecure bool `mapstructure:"cookieSecure"`
	// InternalTokenFile holds the shared token of the other services'
	// internal APIs, where members, wallets and records live.
	InternalTokenFile string `mapstructure:"internalTokenFile"`
	// AuthGrpcAddr, GameGrpcAddr, PaymentGrpcAddr and PlatformGrpcAddr are
	// the gRPC servers (host:port) of auth, where members live, game, where
	// rounds and online players live, payment, where top-up orders, the cash
	// report and reconciliation live, and platform, where wallets, ledger,
	// catalog, providers and the game reports live.
	AuthGrpcAddr     string `mapstructure:"authGrpcAddr"`
	GameGrpcAddr     string `mapstructure:"gameGrpcAddr"`
	PaymentGrpcAddr  string `mapstructure:"paymentGrpcAddr"`
	PlatformGrpcAddr string `mapstructure:"platformGrpcAddr"`
	// PlatformURL is platform's HTTP server, where admin reads the game
	// icons (public) for the admin web.
	PlatformURL     string        `mapstructure:"platformURL"`
	UpstreamTimeout time.Duration `mapstructure:"upstreamTimeout"`

	// AdjustLimit caps one wallet adjustment, in credits, for the roles
	// without the unlimited permission.
	AdjustLimit int64 `mapstructure:"adjustLimit"`
	// ApprovalThreshold: an adjustment of more than this many credits, by
	// any role, waits for a second admin's approval (0: none does).
	ApprovalThreshold int64 `mapstructure:"approvalThreshold"`
	// ApprovalTTL is how long a request waits before it expires.
	ApprovalTTL time.Duration `mapstructure:"approvalTTL"`

	// RateLimitMultiplier scales every per-IP rate limit (1 = production values).
	RateLimitMultiplier int64 `mapstructure:"rateLimitMultiplier"`

	// The live dashboard (docs/04-admin-service.md#live-monitoring).
	// ReportTimezone is where a day starts and ends, as in the reports.
	ReportTimezone string `mapstructure:"reportTimezone"`
	// BigWinMultiple: a round that wins at least this many times its bet is
	// a big win.
	BigWinMultiple int64 `mapstructure:"bigWinMultiple"`
	// DashboardInterval is how often an open dashboard gets its statistics.
	DashboardInterval time.Duration `mapstructure:"dashboardInterval"`
}

func NewConfig(helper config.ConfigHelper) (*Config, error) {
	cfg := Config{
		Issuer:              "slotdemo-admin",
		AccessTTL:           15 * time.Minute,
		RefreshTTL:          12 * time.Hour,
		TOTPIssuer:          "Spinstack Admin",
		LoginTokenTTL:       5 * time.Minute,
		MaxCodeAttempts:     5,
		LoginMaxFailures:    5,
		LockDuration:        15 * time.Minute,
		StepUpWindow:        5 * time.Minute,
		CookieSecure:        true,
		AuthGrpcAddr:        "auth:9090",
		GameGrpcAddr:        "game:9090",
		PlatformURL:         "http://platform:8080",
		PaymentGrpcAddr:     "payment:9090",
		PlatformGrpcAddr:    "platform:9090",
		UpstreamTimeout:     5 * time.Second,
		AdjustLimit:         100000,
		ApprovalThreshold:   10000,
		ApprovalTTL:         24 * time.Hour,
		RateLimitMultiplier: 1,
		ReportTimezone:      "Asia/Taipei",
		BigWinMultiple:      50,
		DashboardInterval:   time.Second,
	}
	if err := helper.UnmarshalKey("admin", &cfg); err != nil {
		return nil, err
	}
	if _, err := time.LoadLocation(cfg.ReportTimezone); err != nil {
		return nil, errors.Wrapf(err, "admin.reportTimezone %q", cfg.ReportTimezone)
	}
	return &cfg, nil
}
