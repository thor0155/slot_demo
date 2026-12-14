package recon

import (
	"context"
	"time"

	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/dao/recond"
	"slotdemo/payment/internal/model/entity"
	"slotdemo/pkg/reportday"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/ticker"
	"go.uber.org/zap"
)

// retryAfter is how long a failed scheduled run waits before it is tried
// again.
const retryAfter = 10 * time.Minute

// Due is the days kind's schedule has to run, oldest first: each day after
// the last one a scheduled run finished, up to the latest due (yesterday
// once reconAt has passed today, else the day before). With no scheduled
// run yet, only the latest due day: a new deployment does not reconcile
// its whole past. A day whose scheduled run failed less than retryAfter
// ago waits.
func (s *Service) Due(ctx context.Context, kind string, at time.Duration) ([]time.Time, error) {
	now := s.now()
	today := s.DayOf(now)
	start, _ := s.Bounds(today)
	latest := today.AddDate(0, 0, -1)
	if now.Before(start.Add(at)) {
		latest = latest.AddDate(0, 0, -1)
	}
	last, err := s.dao.LastScheduledDone(s.db(ctx), kind)
	if err != nil {
		return nil, err
	}
	from := latest
	if last != nil {
		from = reportday.Midnight(*last).AddDate(0, 0, 1)
	}
	var out []time.Time
	for d := from; !d.After(latest); d = d.AddDate(0, 0, 1) {
		failed, err := s.dao.LastScheduledFailure(s.db(ctx), d, kind)
		if err != nil {
			return nil, err
		}
		if failed != nil && now.Sub(*failed) < retryAfter {
			continue
		}
		out = append(out, d)
	}
	return out, nil
}

// Scheduled runs the due days of both kinds, oldest first. A day that
// fails is tried again later; one that runs elsewhere is left to it.
func (s *Service) Scheduled(ctx context.Context, at time.Duration) {
	for _, kind := range []string{entity.ReconProvider, entity.ReconPlatform} {
		days, err := s.Due(ctx, kind, at)
		if err != nil {
			s.logger.Warn("reconciliation days", zap.String("kind", kind), zap.Error(err))
			continue
		}
		for _, d := range days {
			if ctx.Err() != nil {
				return
			}
			r, err := s.Reconcile(ctx, d, kind, recond.ScheduleStarter)
			if errors.Is(err, RunningError) {
				continue
			}
			if err != nil {
				s.logger.Warn("reconciliation not started", zap.String("day", d.Format(time.DateOnly)),
					zap.String("kind", kind), zap.Error(err))
				continue
			}
			s.logger.Info("reconciled", zap.String("day", d.Format(time.DateOnly)), zap.String("kind", kind),
				zap.String("status", r.Status), zap.Int64("matched", r.Matched), zap.Int64("issues", r.Issues),
				zap.Int64("cleared", r.Cleared))
		}
	}
}

// Scheduler runs the scheduled reconciliations every minute, and on close
// waits for the runs admins started.
type Scheduler struct {
	*ticker.Loop
	svc *Service
}

func NewScheduler(cfg *config.Config, s *Service) *Scheduler {
	at := cfg.ReconOffset()
	return &Scheduler{Loop: ticker.New("recon-scheduler", time.Minute, func(ctx context.Context) { s.Scheduled(ctx, at) }), svc: s}
}

// Close stops the schedule and waits for the runs under way.
func (w *Scheduler) Close(ctx context.Context) error {
	err := w.Loop.Close(ctx)
	done := make(chan struct{})
	go func() { w.svc.Wait(); close(done) }()
	select {
	case <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
