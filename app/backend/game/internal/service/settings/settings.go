// Package settings serves the runtime settings admins can change without a
// deploy: bet options and maintenance mode. Values live in the settings
// table; config provides the defaults.
package settings

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/dao/settingd"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
)

var ProvideSet = wire.NewSet(NewService)

const (
	keyBets        = "bets"
	keyMaintenance = "maintenance"
	cacheTTL       = 2 * time.Second
	maxBetOptions  = 20
	maxBet         = 1_000_000 * config.CreditCents
)

// Settings are the current runtime settings. Bets are in cents.
type Settings struct {
	Bets        []int64 `json:"bets"`
	Maintenance bool    `json:"maintenance"`
}

// AllowsBet reports whether bet is one of the options.
func (s *Settings) AllowsBet(bet int64) bool { return slices.Contains(s.Bets, bet) }

type Service struct {
	mysql    db.MysqlDB
	dao      settingd.SettingDao
	defaults Settings

	mu       sync.Mutex
	cached   *Settings
	cachedAt time.Time
}

func NewService(cfg *config.Config, mysql db.MysqlDB, dao settingd.SettingDao) *Service {
	bets := make([]int64, len(cfg.Bets))
	for i, b := range cfg.Bets {
		bets[i] = b * config.CreditCents
	}
	return &Service{mysql: mysql, dao: dao, defaults: Settings{Bets: bets}}
}

// Get returns the settings, cached for a couple of seconds so a spin does
// not query them every time.
func (s *Service) Get(ctx context.Context) (*Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cached != nil && time.Since(s.cachedAt) < cacheTTL {
		return s.cached, nil
	}
	rows, err := s.dao.All(s.mysql.Session().WithContext(ctx))
	if err != nil {
		return nil, err
	}
	out := Settings{Bets: slices.Clone(s.defaults.Bets)}
	for _, r := range rows {
		var target any
		switch r.Key {
		case keyBets:
			target = &out.Bets
		case keyMaintenance:
			target = &out.Maintenance
		default:
			continue
		}
		if err := json.Unmarshal([]byte(r.Value), target); err != nil {
			return nil, errors.Wrapf(err, "setting %s", r.Key)
		}
	}
	s.cached, s.cachedAt = &out, time.Now()
	return s.cached, nil
}

// Update stores new settings. Bets must be 1..20 distinct positive amounts in
// whole credits, ascending.
func (s *Service) Update(ctx context.Context, in Settings) (*Settings, error) {
	if len(in.Bets) == 0 || len(in.Bets) > maxBetOptions {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "bets: 1 to 20 options")
	}
	for i, b := range in.Bets {
		if b <= 0 || b > maxBet || b%config.CreditCents != 0 || (i > 0 && b <= in.Bets[i-1]) {
			return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "bets: ascending whole credits (multiples of 100 cents)")
		}
	}
	bets, _ := json.Marshal(in.Bets)
	maint, _ := json.Marshal(in.Maintenance)
	tx := s.mysql.Session().WithContext(ctx)
	if err := s.dao.Put(tx, keyBets, string(bets)); err != nil {
		return nil, err
	}
	if err := s.dao.Put(tx, keyMaintenance, string(maint)); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.cached = nil
	s.mu.Unlock()
	return s.Get(ctx)
}
