// Package config holds the payment service settings (key "payment" in
// configs/server*.yaml).
package config

import (
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the report timezone, without the system's zone files

	"github.com/cockroachdb/errors"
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
	// PlatformGrpcAddr is the platform service's gRPC server (host:port),
	// which credits paid orders and lists its deposits.
	PlatformGrpcAddr string `mapstructure:"platformGrpcAddr"`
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

	// The cash reports (docs/12-accounting.md): days run midnight to
	// midnight in ReportTimezone (platform's too); open days are rebuilt
	// every ReportInterval, and a day closes once ReportCloseAfter has
	// passed since it ended.
	ReportTimezone   string        `mapstructure:"reportTimezone"`
	ReportInterval   time.Duration `mapstructure:"reportInterval"`
	ReportCloseAfter time.Duration `mapstructure:"reportCloseAfter"`
	// ReconAt is when, each day in the report timezone (HH:MM), the day
	// before is reconciled. It must come after both sides closed that day.
	ReconAt string `mapstructure:"reconAt"`
	// ReconTimeout bounds one reconciliation run.
	ReconTimeout time.Duration `mapstructure:"reconTimeout"`
}

// Location is the report timezone.
func (c *Config) Location() *time.Location {
	loc, _ := time.LoadLocation(c.ReportTimezone) // checked by NewConfig
	return loc
}

// ReconOffset is ReconAt as the time since midnight.
func (c *Config) ReconOffset() time.Duration {
	d, _ := parseClock(c.ReconAt) // checked by NewConfig
	return d
}

// parseClock reads HH:MM.
func parseClock(s string) (time.Duration, error) {
	h, m, ok := strings.Cut(s, ":")
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if !ok || len(h) != 2 || len(m) != 2 || err1 != nil || err2 != nil || hh > 23 || mm > 59 || hh < 0 || mm < 0 {
		return 0, errors.Newf("want HH:MM, got %q", s)
	}
	return time.Duration(hh)*time.Hour + time.Duration(mm)*time.Minute, nil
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
		PlatformGrpcAddr:    "platform:9090",
		MockAPIURL:          "http://localhost:8080",
		QueryTimeout:        5 * time.Second,
		DepositLimits:       Limits{Daily: 10000, Weekly: 30000, Monthly: 60000},
		LimitIncreaseDelay:  24 * time.Hour,
		OrderTTL:            30 * time.Minute,
		CreditInterval:      2 * time.Second,
		CreditTimeout:       5 * time.Second,
		RateLimitMultiplier: 1,
		ReportTimezone:      "Asia/Taipei",
		ReportInterval:      5 * time.Minute,
		ReportCloseAfter:    time.Hour,
		ReconAt:             "01:30",
		ReconTimeout:        5 * time.Minute,
		Packs: []Pack{
			{Code: "pack_100", Price: 100, Credits: 1000},
			{Code: "pack_500", Price: 500, Credits: 5500},
			{Code: "pack_1000", Price: 1000, Credits: 12000},
		},
	}
	if err := helper.UnmarshalKey("payment", &cfg); err != nil {
		return nil, err
	}
	if _, err := time.LoadLocation(cfg.ReportTimezone); err != nil {
		return nil, errors.Wrapf(err, "payment.reportTimezone %q", cfg.ReportTimezone)
	}
	if cfg.ReportInterval <= 0 || cfg.ReconTimeout <= 0 {
		return nil, errors.New("payment.reportInterval and payment.reconTimeout must be positive")
	}
	if cfg.ReportCloseAfter < 0 {
		return nil, errors.Errorf("payment.reportCloseAfter must not be negative, got %s", cfg.ReportCloseAfter)
	}
	at, err := parseClock(cfg.ReconAt)
	if err != nil {
		return nil, errors.Wrap(err, "payment.reconAt")
	}
	// platform's deposits of the day before are complete only once it closed
	// that day (docs/12-accounting.md); payment's close the same way
	if at < cfg.ReportCloseAfter {
		return nil, errors.Errorf("payment.reconAt %s comes before the day closes (%s after midnight)", cfg.ReconAt, cfg.ReportCloseAfter)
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
