// Package monitor is the live dashboard (docs/04-admin-service.md#live-monitoring):
// it counts the rounds platform closes (the platform.round.closed events)
// into Redis, and pushes the figures and the rounds to the dashboards open
// on admin's WebSocket.
package monitor

import (
	"context"
	"strconv"
	"sync"
	"time"

	"slotdemo/admin/internal/config"
	"slotdemo/admin/internal/service/upstream"
	authv1 "slotdemo/pkg/pb/slotdemo/auth/v1"
	gamev1 "slotdemo/pkg/pb/slotdemo/game/v1"
	"slotdemo/pkg/pbx"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/obj"
	"go.uber.org/zap"
)

var ProvideSet = wire.NewSet(ProvideStats, NewService, NewGuard, NewConsumer, NewPusher, ProvideObjects)

// Objects are the dashboard's background workers.
type Objects obj.Objects

func ProvideObjects(c *Consumer, p *Pusher) Objects { return Objects{c, p} }

func ProvideStats(cfg *config.Config, rdb db.RedisDB) (*Stats, error) {
	loc, err := time.LoadLocation(cfg.ReportTimezone)
	if err != nil {
		return nil, err
	}
	return NewStats(rdb.Client, loc, cfg.BigWinMultiple), nil
}

// Today is the day's totals so far. RTP is Win / Bet (0 without bets).
type Today struct {
	Date    string  `json:"date" msgpack:"date"` // yyyy-mm-dd in the report timezone
	Bet     int64   `json:"bet" msgpack:"bet"`
	Win     int64   `json:"win" msgpack:"win"`
	GGR     int64   `json:"ggr" msgpack:"ggr"`
	RTP     float64 `json:"rtp" msgpack:"rtp"`
	Rounds  int64   `json:"rounds" msgpack:"rounds"`
	Players int64   `json:"players" msgpack:"players"` // estimated (HyperLogLog)
}

// Minute is one minute of the trend; At is its start (unix milliseconds).
type Minute struct {
	At     int64 `json:"at" msgpack:"at"`
	Bet    int64 `json:"bet" msgpack:"bet"`
	Win    int64 `json:"win" msgpack:"win"`
	Rounds int64 `json:"rounds" msgpack:"rounds"`
}

// Dashboard is what DashboardTick carries and GET /dashboard/summary
// answers. Online is -1 when game could not say.
type Dashboard struct {
	At      int64    `json:"at" msgpack:"at"` // unix milliseconds
	Online  int      `json:"online" msgpack:"online"`
	Today   Today    `json:"today" msgpack:"today"`
	Minutes []Minute `json:"minutes" msgpack:"minutes"`
}

// Round is a closed round in the feeds. Multiple is Win / Bet (0 without a
// bet); ClosedAt is unix milliseconds.
type Round struct {
	GameCode string  `json:"game_code" msgpack:"game_code"`
	RoundID  string  `json:"round_id" msgpack:"round_id"`
	UserID   string  `json:"user_id" msgpack:"user_id"`
	Nickname string  `json:"nickname" msgpack:"nickname"`
	Bet      int64   `json:"bet" msgpack:"bet"`
	Win      int64   `json:"win" msgpack:"win"`
	Multiple float64 `json:"multiple" msgpack:"multiple"`
	Big      bool    `json:"big" msgpack:"big"`
	ClosedAt int64   `json:"closed_at" msgpack:"closed_at"`
}

// Feed is the latest rounds and big wins, newest first.
type Feed struct {
	Rounds  []Round `json:"rounds"`
	BigWins []Round `json:"big_wins"`
}

// onlineTTL is how long a count of online players is reused: every node's
// dashboards share one count instead of asking game every second.
const onlineTTL = 5 * time.Second

// nameTTL is how long a member's nickname is kept for the feed; a lookup
// that failed is not tried again for nameFailTTL, so a slow or down auth
// is not asked for every event (the feed shows the member's ID instead).
const (
	nameTTL     = 10 * time.Minute
	nameFailTTL = 30 * time.Second
	nameLimit   = 10000
)

type name struct {
	nick string
	exp  time.Time
}

// Service reads the dashboard: the figures, with the players online from
// game, and the feeds.
type Service struct {
	stats  *Stats
	up     *upstream.Services
	logger *zap.Logger

	onlineMu sync.Mutex // held while game is asked, so one asks at a time
	online   int
	onlineAt time.Time
	namesMu  sync.Mutex
	names    map[string]name
}

func NewService(stats *Stats, up *upstream.Services, logger *zap.Logger) *Service {
	return &Service{stats: stats, up: up, logger: logger.Named("monitor"), names: map[string]name{}}
}

// Online is the number of players connected to a game, at most onlineTTL
// old; -1 when game does not answer.
func (s *Service) Online(ctx context.Context) int {
	s.onlineMu.Lock()
	defer s.onlineMu.Unlock()
	if time.Since(s.onlineAt) < onlineTTL {
		return s.online
	}
	n := -1
	if on, err := s.up.Players.ListOnlinePlayers(ctx, &gamev1.ListOnlinePlayersRequest{}); err != nil {
		s.logger.Warn("players online", zap.Error(err))
	} else {
		n = len(on.GetUserIds())
	}
	s.online, s.onlineAt = n, time.Now()
	return s.online
}

// Dashboard is the figures now.
func (s *Service) Dashboard(ctx context.Context) (*Dashboard, error) {
	d, err := s.stats.Figures(ctx, time.Now())
	if err != nil {
		return nil, err
	}
	d.Online = s.Online(ctx)
	return d, nil
}

// Feed is the latest rounds and big wins.
func (s *Service) Feed(ctx context.Context) (*Feed, error) { return s.stats.Feed(ctx) }

// Nickname is a member's nickname for the feed, "" when auth does not say.
func (s *Service) Nickname(ctx context.Context, userID string) string {
	s.namesMu.Lock()
	n, ok := s.names[userID]
	s.namesMu.Unlock()
	if ok && time.Now().Before(n.exp) {
		return n.nick
	}
	nick, ttl := "", nameTTL
	id, err := strconv.ParseUint(userID, 10, 64)
	if err != nil || id == 0 {
		return ""
	}
	res, err := s.up.Users.ListUsers(ctx, &authv1.ListUsersRequest{Ids: []uint64{id}, Page: pbx.Request(1, 1)})
	if err != nil {
		s.logger.Warn("member nickname", zap.String("user_id", userID), zap.Error(err))
		ttl = nameFailTTL
	} else if u := res.GetUsers(); len(u) == 1 && u[0].GetId() == id {
		nick = u[0].GetNickname()
	}
	s.namesMu.Lock()
	if len(s.names) >= nameLimit {
		clear(s.names)
	}
	s.names[userID] = name{nick: nick, exp: time.Now().Add(ttl)}
	s.namesMu.Unlock()
	return nick
}
