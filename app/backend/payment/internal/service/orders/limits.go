package orders

import (
	"context"
	"fmt"
	"time"

	"slotdemo/payment/internal/model"
	"slotdemo/payment/internal/model/entity"
	"slotdemo/pkg/apierr"

	"github.com/thor0155/go-framework/errorx"
	"gorm.io/gorm"
)

// period is one deposit limit: a rolling window and where its values live.
type period struct {
	name    string
	window  time.Duration
	cap     func(s *Service) int64                   // the platform's limit
	own     func(l *entity.DepositLimit) *int64      // the player's own (0: none)
	pending func(l *entity.DepositLimit) **int64     // a raise waiting
	at      func(l *entity.DepositLimit) **time.Time // when it applies
}

var periods = []period{
	{"daily", 24 * time.Hour, func(s *Service) int64 { return s.cfg.DepositLimits.Daily },
		func(l *entity.DepositLimit) *int64 { return &l.Daily }, func(l *entity.DepositLimit) **int64 { return &l.PendingDaily },
		func(l *entity.DepositLimit) **time.Time { return &l.PendingDailyAt }},
	{"weekly", 7 * 24 * time.Hour, func(s *Service) int64 { return s.cfg.DepositLimits.Weekly },
		func(l *entity.DepositLimit) *int64 { return &l.Weekly }, func(l *entity.DepositLimit) **int64 { return &l.PendingWeekly },
		func(l *entity.DepositLimit) **time.Time { return &l.PendingWeeklyAt }},
	{"monthly", 30 * 24 * time.Hour, func(s *Service) int64 { return s.cfg.DepositLimits.Monthly },
		func(l *entity.DepositLimit) *int64 { return &l.Monthly }, func(l *entity.DepositLimit) **int64 { return &l.PendingMonthly },
		func(l *entity.DepositLimit) **time.Time { return &l.PendingMonthlyAt }},
}

// effective is the limit that applies: the player's own, never above the
// platform's; the platform's when the player has none (0).
func effective(cap, own int64) int64 {
	if own == 0 || own > cap {
		return cap
	}
	return own
}

// applyDue moves each pending raise whose time has come into the limits; it
// reports whether l changed.
func applyDue(l *entity.DepositLimit, now time.Time) bool {
	changed := false
	for _, p := range periods {
		pv, at := p.pending(l), p.at(l)
		if *pv == nil || *at == nil || now.Before(**at) {
			continue
		}
		*p.own(l), *pv, *at = **pv, nil, nil
		changed = true
	}
	return changed
}

// lockLimits locks the player's limits (see limitd.LimitDao.Lock) and
// applies a pending change that is due.
func (s *Service) lockLimits(tx *gorm.DB, userID uint64, now time.Time) (*entity.DepositLimit, error) {
	l, err := s.limits.Lock(tx, userID)
	if err != nil {
		return nil, err
	}
	if applyDue(l, now) {
		l.UpdatedAt = now
		if err := s.limits.Save(tx, l); err != nil {
			return nil, err
		}
	}
	return l, nil
}

// checkLimits refuses an order of amount that would take the player past one
// of their limits, counting the orders of each window that are pending, paid
// or credited. It runs under the limits lock, before the order is added.
func (s *Service) checkLimits(tx *gorm.DB, l *entity.DepositLimit, amount int64, now time.Time) error {
	for _, p := range periods {
		limit := effective(p.cap(s), *p.own(l))
		used, err := s.dao.SumSince(tx, l.UserID, now.Add(-p.window))
		if err != nil {
			return err
		}
		if used+amount > limit {
			return errorx.Errorf(apierr.CodeDepositLimitExceeded,
				fmt.Sprintf("%s deposit limit: %d of %d used, this order is %d", p.name, used, limit, amount))
		}
	}
	return nil
}

// Limits returns the player's deposit limits with what each window has used.
func (s *Service) Limits(ctx context.Context, userID uint64) (*model.LimitsView, error) {
	var out *model.LimitsView
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		now := s.now()
		l, err := s.lockLimits(tx, userID, now)
		if err != nil {
			return err
		}
		out, err = s.limitsView(tx, l, now)
		return err
	})
	return out, err
}

func (s *Service) limitsView(tx *gorm.DB, l *entity.DepositLimit, now time.Time) (*model.LimitsView, error) {
	out := &model.LimitsView{IncreaseDelay: int64(s.cfg.LimitIncreaseDelay / time.Second)}
	for _, p := range periods {
		used, err := s.dao.SumSince(tx, l.UserID, now.Add(-p.window))
		if err != nil {
			return nil, err
		}
		own := *p.own(l)
		v := model.LimitView{Period: p.name, PlatformLimit: p.cap(s), OwnLimit: ownView(own),
			Limit: effective(p.cap(s), own), Used: used}
		v.Remaining = max(v.Limit-used, 0)
		if pv := *p.pending(l); pv != nil {
			v.Pending = &model.PendingLimitView{OwnLimit: ownView(*pv), EffectiveAt: **p.at(l)}
		}
		out.Limits = append(out.Limits, v)
	}
	return out, nil
}

func ownView(v int64) *int64 {
	if v == 0 {
		return nil
	}
	return &v
}

// LimitsInput is the player's own limits to change, by period name; a nil
// value is none. A period left out is left as it is, its pending raise too.
type LimitsInput map[string]*int64

// SetLimits changes the player's own limits for the periods in in. A
// stricter limit (or the same) applies at once and drops a pending raise of
// that period; a looser one, or none, waits LimitIncreaseDelay, as
// responsible gambling rules ask, so a player cannot raise a limit in the
// heat of the moment. Asking again for the raise already pending keeps its
// time. Each limit is positive and at most the platform's.
func (s *Service) SetLimits(ctx context.Context, userID uint64, in LimitsInput) (*model.LimitsView, error) {
	if len(in) == 0 {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "no limit to change")
	}
	known := 0
	for _, p := range periods {
		v, ok := in[p.name]
		if !ok {
			continue
		}
		known++
		if v != nil && (*v <= 0 || *v > p.cap(s)) {
			return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest,
				fmt.Sprintf("%s: between 1 and the platform's limit, %d", p.name, p.cap(s)))
		}
	}
	if known != len(in) {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "limits are daily, weekly and monthly")
	}
	var out *model.LimitsView
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		now := s.now()
		l, err := s.lockLimits(tx, userID, now)
		if err != nil {
			return err
		}
		for _, p := range periods {
			v, ok := in[p.name]
			if !ok {
				continue
			}
			next := int64(0)
			if v != nil {
				next = *v
			}
			own, pending, pat := p.own(l), p.pending(l), p.at(l)
			switch {
			case effective(p.cap(s), next) <= effective(p.cap(s), *own):
				*own, *pending, *pat = next, nil, nil
			case *pending != nil && **pending == next:
				// the raise already waiting: keep its time
			default:
				// as stored (datetime(3)), so this answer and later reads agree
				at := now.Add(s.cfg.LimitIncreaseDelay).Truncate(time.Millisecond)
				*pending, *pat = &next, &at
			}
		}
		l.UpdatedAt = now
		if err := s.limits.Save(tx, l); err != nil {
			return err
		}
		out, err = s.limitsView(tx, l, now)
		return err
	})
	return out, err
}
