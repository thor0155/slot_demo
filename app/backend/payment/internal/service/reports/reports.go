// Package reports is the cash report (docs/12-accounting.md): each day's
// orders are rebuilt into the report tables, as platform does with its
// ledger, and read from them by period and pack.
package reports

import (
	"context"
	"time"

	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/dao/reportd"
	"slotdemo/payment/internal/model/entity"
	"slotdemo/pkg/reportday"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/ticker"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService, NewWorker)

// Service rebuilds report days and reads the cash report.
type Service struct {
	reportday.Calendar
	mysql      db.MysqlDB
	dao        reportd.ReportDao
	closeAfter time.Duration
	logger     *zap.Logger
	now        func() time.Time
}

func NewService(cfg *config.Config, mysql db.MysqlDB, dao reportd.ReportDao, logger *zap.Logger) *Service {
	return &Service{Calendar: reportday.Calendar{Loc: cfg.Location()}, mysql: mysql, dao: dao,
		closeAfter: cfg.ReportCloseAfter, logger: logger.Named("reports"), now: time.Now}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

// Rebuilt is what a rebuild made of a day.
type Rebuilt struct {
	Day             string `json:"day"`
	Status          string `json:"status"`
	Created         int64  `json:"created"`
	Paid            int64  `json:"paid"`
	PaidAmount      int64  `json:"paid_amount"`
	Credited        int64  `json:"credited"`
	CreditedCredits int64  `json:"credited_credits"`
	Skipped         bool   `json:"skipped,omitempty"` // closed, left as it was
}

func rebuilt(d *entity.ReportDay) *Rebuilt {
	return &Rebuilt{Day: d.Day.Format(time.DateOnly), Status: d.Status, Created: d.Created, Paid: d.Paid,
		PaidAmount: d.PaidAmount, Credited: d.Credited, CreditedCredits: d.CreditedCredits}
}

// Rebuild recomputes day from the orders and puts its rows in place of the
// ones it had, in one transaction, with the day's row locked: run twice, it
// makes the same rows. A closed day is left alone unless force. The day
// closes once closeAfter has passed since it ended. Orders expire within
// their TTL, so every order created that day has its outcome by then.
func (s *Service) Rebuild(ctx context.Context, day time.Time, force bool) (*Rebuilt, error) {
	start, end := s.Bounds(day)
	var out *Rebuilt
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		d, err := s.dao.LockDay(tx, day)
		if err != nil {
			return err
		}
		d.Day = reportday.Midnight(d.Day)
		if d.Status == entity.ReportClosed && !force {
			out = rebuilt(d)
			out.Skipped = true
			return nil
		}
		before := *d
		rows, err := s.dao.Rows(tx, day, start, end)
		if err != nil {
			return err
		}
		d.Created, d.Paid, d.PaidAmount, d.Credited, d.CreditedCredits = 0, 0, 0, 0, 0
		for _, r := range rows {
			d.Created += r.Created
			d.Paid += r.Paid
			d.PaidAmount += r.PaidAmount
			d.Credited += r.Credited
			d.CreditedCredits += r.CreditedCredits
		}
		now := s.now()
		d.RebuiltAt = now
		d.Status = entity.ReportOpen
		if reportday.Closes(end, now, s.closeAfter) {
			d.Status = entity.ReportClosed
		}
		if err := s.dao.Replace(tx, d, rows); err != nil {
			return err
		}
		if force && before.Status == entity.ReportClosed {
			s.logger.Info("closed day rebuilt", zap.String("day", day.Format(time.DateOnly)),
				zap.Int64("paid_amount_before", before.PaidAmount), zap.Int64("paid_amount", d.PaidAmount),
				zap.Int64("credited_credits_before", before.CreditedCredits), zap.Int64("credited_credits", d.CreditedCredits))
		}
		out = rebuilt(d)
		return nil
	})
	return out, err
}

// Due is the days a run rebuilds (reportday.Due); with no day reported
// yet, it starts at the day of the first order.
func (s *Service) Due(ctx context.Context) ([]time.Time, error) {
	today := s.DayOf(s.now())
	open, err := s.dao.OpenDaysBefore(s.db(ctx), today.AddDate(0, 0, -1))
	if err != nil {
		return nil, err
	}
	last, err := s.dao.LastDay(s.db(ctx))
	if err != nil || last != nil {
		return reportday.Due(today, open, last, nil), err
	}
	first, err := s.dao.FirstOrderAt(s.db(ctx))
	if err != nil {
		return nil, err
	}
	if first != nil {
		d := s.DayOf(*first)
		first = &d
	}
	return reportday.Due(today, open, nil, first), nil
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

// Worker runs the rebuild once at start, so days missed while the service
// was down are caught up at once, then every reportInterval.
type Worker struct {
	*ticker.Loop
	svc    *Service
	ctx    context.Context // of the first run, cancelled by Close
	cancel context.CancelFunc
}

func NewWorker(cfg *config.Config, s *Service) *Worker {
	ctx, cancel := context.WithCancel(context.Background())
	return &Worker{Loop: ticker.New("report-worker", cfg.ReportInterval, s.Run), svc: s, ctx: ctx, cancel: cancel}
}

func (w *Worker) Start() {
	w.svc.Run(w.ctx)
	w.Loop.Start()
}

// Close stops the worker and waits for a running rebuild to finish.
func (w *Worker) Close(ctx context.Context) error {
	w.cancel()
	return w.Loop.Close(ctx)
}

// Cash is the orders of a period (and of a pack, when asked by pack).
// Amounts are in the (simulated) currency, credits in cents. Closed says
// every day of the period in the range is closed.
type Cash struct {
	Period          string `json:"period"`
	PackCode        string `json:"pack_code,omitempty"`
	Created         int64  `json:"created"`
	Paid            int64  `json:"paid"`
	PaidAmount      int64  `json:"paid_amount"`
	Credited        int64  `json:"credited"`
	CreditedCredits int64  `json:"credited_credits"`
	Failed          int64  `json:"failed"`
	Expired         int64  `json:"expired"`
	Closed          bool   `json:"closed"`
}

// Payments is the cash report of r by group: one row per period, every
// period listed; or, byPack, one row per period and pack sold in it.
func (s *Service) Payments(ctx context.Context, r reportday.Range, group string, byPack bool) ([]Cash, error) {
	sqlFmt, goFmt := reportday.PeriodFormat(group)
	days := map[string]int64{} // days of the range in each period
	var periods []string
	for _, d := range r.Days() {
		key := d.Format(goFmt)
		if days[key] == 0 {
			periods = append(periods, key)
		}
		days[key]++
	}
	closed := map[string]bool{}
	reported, err := s.dao.Days(s.db(ctx), r.From, r.To, sqlFmt)
	if err != nil {
		return nil, err
	}
	for _, d := range reported {
		closed[d.Key] = d.Closed == days[d.Key]
	}
	rows, err := s.dao.Cash(s.db(ctx), r.From, r.To, sqlFmt, byPack)
	if err != nil {
		return nil, err
	}
	cash := func(p reportd.PeriodCash) Cash {
		return Cash{Period: p.Key, PackCode: p.PackCode, Created: p.Created, Paid: p.Paid, PaidAmount: p.PaidAmount,
			Credited: p.Credited, CreditedCredits: p.CreditedCredits, Failed: p.Failed, Expired: p.Expired,
			Closed: closed[p.Key]}
	}
	if byPack {
		out := make([]Cash, len(rows))
		for i, p := range rows {
			out[i] = cash(p)
		}
		return out, nil
	}
	byKey := map[string]reportd.PeriodCash{}
	for _, p := range rows {
		byKey[p.Key] = p
	}
	out := make([]Cash, len(periods))
	for i, key := range periods {
		p := byKey[key]
		p.Key = key
		out[i] = cash(p)
	}
	return out, nil
}

// RebuildRange rebuilds every day of r, closed days too: after a fix to the
// data. A day after today is refused.
func (s *Service) RebuildRange(ctx context.Context, r reportday.Range) ([]*Rebuilt, error) {
	if r.To.After(s.DayOf(s.now())) {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "to is after today")
	}
	var out []*Rebuilt
	for _, d := range r.Days() {
		b, err := s.Rebuild(ctx, d, true)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}
