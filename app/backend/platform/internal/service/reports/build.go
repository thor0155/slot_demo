// Package reports is the gaming reports (docs/12-accounting.md): each day's
// figures are rebuilt from the ledger and the rounds into the report
// tables, and read from them by period, game and player.
package reports

import (
	"context"
	"slices"
	"time"

	"slotdemo/platform/internal/config"
	"slotdemo/platform/internal/dao/reportd"
	"slotdemo/platform/internal/model/entity"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService, NewWorker)

// Service rebuilds report days and reads the reports.
type Service struct {
	mysql      db.MysqlDB
	dao        reportd.ReportDao
	loc        *time.Location
	closeAfter time.Duration
	logger     *zap.Logger
	now        func() time.Time
}

func NewService(cfg *config.Config, mysql db.MysqlDB, dao reportd.ReportDao, logger *zap.Logger) *Service {
	return &Service{mysql: mysql, dao: dao, loc: cfg.Location(), closeAfter: cfg.ReportCloseAfter,
		logger: logger.Named("reports"), now: time.Now}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

// DayOf is the report day of t: its date in the report timezone, kept as
// midnight UTC (how a DATE column reads back).
func (s *Service) DayOf(t time.Time) time.Time {
	t = t.In(s.loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// Bounds is when day starts and ends, as instants.
func (s *Service) Bounds(day time.Time) (start, end time.Time) {
	start = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, s.loc)
	return start.UTC(), start.AddDate(0, 0, 1).UTC()
}

// Rebuilt is what a rebuild made of a day.
type Rebuilt struct {
	Day     string `json:"day"`
	Status  string `json:"status"`
	Bets    int64  `json:"bets"` // net of rollbacks
	Wins    int64  `json:"wins"`
	Rounds  int64  `json:"rounds"`
	Players int64  `json:"players"`
	Skipped bool   `json:"skipped,omitempty"` // closed, left as it was
}

// Rebuild recomputes day from the ledger and the rounds and puts its rows
// in place of the ones it had, in one transaction: run twice, it makes the
// same rows. The day's row is locked first, so two nodes never rebuild a
// day at once. A closed day is left alone unless force. The day closes
// once closeAfter has passed since it ended; it was rebuilt after its end
// then, so nothing can still change it.
func (s *Service) Rebuild(ctx context.Context, day time.Time, force bool) (*Rebuilt, error) {
	start, end := s.Bounds(day)
	var out *Rebuilt
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		d, err := s.dao.LockDay(tx, day)
		if err != nil {
			return err
		}
		if d.Status == entity.ReportClosed && !force {
			out = &Rebuilt{Day: day.Format(time.DateOnly), Status: d.Status, Bets: d.Bets, Wins: d.Wins, Rounds: d.Rounds,
				Players: d.Players, Skipped: true}
			return nil
		}
		before := *d
		players, err := s.dao.PlayerRows(tx, day, start, end)
		if err != nil {
			return err
		}
		wallets, err := s.dao.WalletRows(tx, day, start, end)
		if err != nil {
			return err
		}
		if d.NewWallets, err = s.dao.NewWallets(tx, start, end); err != nil {
			return err
		}
		d.Bets, d.Wins, d.Rounds, d.Players = 0, 0, 0, 0
		for _, p := range players {
			d.Bets += p.Bets - p.Rollbacks
			d.Wins += p.Wins
			d.Rounds += p.Rounds
		}
		d.Players = activePlayers(players)
		now := s.now()
		d.RebuiltAt = now
		d.Status = entity.ReportOpen
		if !now.Before(end.Add(s.closeAfter)) {
			d.Status = entity.ReportClosed
		}
		if err := s.dao.Replace(tx, d, players, wallets); err != nil {
			return err
		}
		if force && before.Status == entity.ReportClosed {
			s.logger.Info("closed day rebuilt", zap.String("day", day.Format(time.DateOnly)),
				zap.Int64("bets_before", before.Bets), zap.Int64("bets", d.Bets),
				zap.Int64("wins_before", before.Wins), zap.Int64("wins", d.Wins),
				zap.Int64("rounds_before", before.Rounds), zap.Int64("rounds", d.Rounds))
		}
		out = &Rebuilt{Day: day.Format(time.DateOnly), Status: d.Status, Bets: d.Bets, Wins: d.Wins, Rounds: d.Rounds,
			Players: d.Players}
		return nil
	})
	return out, err
}

// activePlayers counts the players who started a round: a player with only
// a payout (a round started the day before) is not active that day.
func activePlayers(rows []*entity.ReportPlayerDaily) int64 {
	seen := map[uint64]bool{}
	for _, r := range rows {
		if r.Rounds > 0 {
			seen[r.UserID] = true
		}
	}
	return int64(len(seen))
}

// Due is the days a run rebuilds, oldest first: today and yesterday; every
// earlier day still open (a stop before it closed); and every day missing
// since the last one reported (a stop of days). With no day reported yet,
// it starts at the day of the first ledger entry, or today.
func (s *Service) Due(ctx context.Context) ([]time.Time, error) {
	today := s.DayOf(s.now())
	yesterday := today.AddDate(0, 0, -1)
	set := map[time.Time]bool{today: true}
	open, err := s.dao.OpenDaysBefore(s.db(ctx), yesterday)
	if err != nil {
		return nil, err
	}
	for _, d := range open {
		set[midnight(d)] = true
	}
	last, err := s.dao.LastDay(s.db(ctx))
	if err != nil {
		return nil, err
	}
	var from time.Time
	if last != nil {
		from = midnight(*last).AddDate(0, 0, 1)
	} else {
		first, err := s.dao.FirstEntryAt(s.db(ctx))
		if err != nil {
			return nil, err
		}
		from = today
		if first != nil {
			from = s.DayOf(*first)
		}
	}
	if last != nil || from.Before(today) {
		set[yesterday] = true
	}
	for d := from; d.Before(today); d = d.AddDate(0, 0, 1) {
		set[d] = true
	}
	out := make([]time.Time, 0, len(set))
	for d := range set {
		if !d.After(today) {
			out = append(out, d)
		}
	}
	sortDays(out)
	return out, nil
}

// midnight is a DATE read back from MySQL as midnight UTC of its date.
func midnight(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func sortDays(days []time.Time) {
	slices.SortFunc(days, func(a, b time.Time) int { return a.Compare(b) })
}

// Run rebuilds the due days, oldest first; a day that fails is logged and
// tried again next run.
func (s *Service) Run(ctx context.Context) {
	days, err := s.Due(ctx)
	if err != nil {
		s.logger.Warn("report days", zap.Error(err))
		return
	}
	for _, d := range days {
		if ctx.Err() != nil {
			return
		}
		r, err := s.Rebuild(ctx, d, false)
		if err != nil {
			s.logger.Warn("report day not rebuilt", zap.String("day", d.Format(time.DateOnly)), zap.Error(err))
			continue
		}
		if !r.Skipped {
			s.logger.Debug("report day rebuilt", zap.String("day", r.Day), zap.String("status", r.Status))
		}
	}
}

// Worker runs the rebuild once at start, then every reportInterval. It is
// a lifecycle server.
type Worker struct {
	svc      *Service
	interval time.Duration
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
}

func NewWorker(cfg *config.Config, s *Service) *Worker {
	ctx, cancel := context.WithCancel(context.Background())
	return &Worker{svc: s, interval: cfg.ReportInterval, ctx: ctx, cancel: cancel, done: make(chan struct{})}
}

func (w *Worker) Name() string { return "report-worker" }

func (w *Worker) Start() {
	defer close(w.done)
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		w.svc.Run(w.ctx)
		select {
		case <-w.ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Close stops the worker and waits for a running rebuild to finish.
func (w *Worker) Close(ctx context.Context) error {
	w.cancel()
	select {
	case <-w.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
