// Package recon reconciles the money that crosses payment's two boundaries
// (docs/12-accounting.md#reconciliation): the provider's statement against
// our paid orders, and our credited orders against platform's deposits.
// Records are matched by key across midnight, and the issues a run finds
// are kept across runs until an admin resolves them.
package recon

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"time"

	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/dao/recond"
	"slotdemo/payment/internal/model/entity"
	"slotdemo/payment/internal/service/orders"
	"slotdemo/payment/internal/service/platformclient"
	"slotdemo/pkg/reportday"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService, NewScheduler)

// Issues a provider run finds.
const (
	IssueNotPaidHere    = "not_paid_here"    // charged by the provider, no paid order here
	IssueNotOnStatement = "not_on_statement" // paid here, not on the statement
	IssueAmountDiffers  = "amount_differs"   // both, for different amounts
)

// Issues a platform run finds.
const (
	IssueNoDeposit       = "no_deposit"        // credited here, no deposit in platform
	IssueNoCreditedOrder = "no_credited_order" // a deposit in platform, no credited order here
	IssueCreditsDiffer   = "credits_differ"    // both, for different credits
	IssueNotCredited     = "not_credited"      // still paid an hour after it was paid
)

// stuckAfter is how long a paid order may wait for its credit before it is
// an issue.
const stuckAfter = time.Hour

// Service runs reconciliations and keeps their issues.
type Service struct {
	reportday.Calendar
	mysql    db.MysqlDB
	dao      recond.ReconDao
	provider orders.Provider
	deposits platformclient.Deposits
	timeout  time.Duration
	logger   *zap.Logger
	now      func() time.Time
	runs     sync.WaitGroup // runs started by Start
}

func NewService(cfg *config.Config, mysql db.MysqlDB, dao recond.ReconDao, p orders.Provider,
	d platformclient.Deposits, logger *zap.Logger) *Service {
	return &Service{Calendar: reportday.Calendar{Loc: cfg.Location()}, mysql: mysql, dao: dao, provider: p,
		deposits: d, timeout: cfg.ReconTimeout, logger: logger.Named("recon"), now: time.Now}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

// RunningError is a run started while one for the same day and kind runs.
var RunningError = errorx.Errorf(errorx.ErrorCodeConflict, recond.ErrRunning.Error())

// ValidKind reports whether kind is a reconciliation kind.
func ValidKind(kind string) bool { return kind == entity.ReconProvider || kind == entity.ReconPlatform }

// begin records a running run of day and kind. Runs left running by a
// stopped process are failed first, so they hold nothing up.
func (s *Service) begin(ctx context.Context, day time.Time, kind, by string) (*entity.ReconRun, error) {
	if !ValidKind(kind) {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "kind: provider or platform")
	}
	if day.After(s.DayOf(s.now())) {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "day is after today")
	}
	if n, err := s.dao.FailStale(s.db(ctx), s.now().Add(-2*s.timeout)); err != nil {
		return nil, err
	} else if n > 0 {
		s.logger.Warn("runs stopped before they finished, failed", zap.Int64("runs", n))
	}
	key := day.Format(time.DateOnly) + ":" + kind
	r := &entity.ReconRun{Day: day, Kind: kind, Status: entity.RunRunning, StartedBy: by, RunningKey: &key,
		StartedAt: s.now()}
	if err := s.dao.CreateRun(s.db(ctx), r); err != nil {
		if errors.Is(err, recond.ErrRunning) {
			return nil, RunningError
		}
		return nil, err
	}
	return r, nil
}

// Start starts a run of day and kind and answers at once with it, running;
// the run goes on in the background, within the run timeout.
func (s *Service) Start(ctx context.Context, day time.Time, kind, by string) (*entity.ReconRun, error) {
	r, err := s.begin(ctx, day, kind, by)
	if err != nil {
		return nil, err
	}
	view := *r
	s.runs.Add(1)
	go func() {
		defer s.runs.Done()
		s.finish(context.WithoutCancel(ctx), r)
	}()
	return &view, nil
}

// Reconcile runs day and kind to the end and answers with the finished run.
func (s *Service) Reconcile(ctx context.Context, day time.Time, kind, by string) (*entity.ReconRun, error) {
	r, err := s.begin(ctx, day, kind, by)
	if err != nil {
		return nil, err
	}
	s.finish(ctx, r)
	return r, nil
}

// Wait waits for the runs Start started.
func (s *Service) Wait() { s.runs.Wait() }

// finish runs r and records its outcome.
func (s *Service) finish(ctx context.Context, r *entity.ReconRun) {
	rctx, cancel := context.WithTimeout(ctx, s.timeout)
	err := s.run(rctx, r)
	cancel()
	now := s.now()
	r.FinishedAt, r.RunningKey = &now, nil
	r.Status = entity.RunDone
	if err != nil {
		r.Status, r.Error = entity.RunFailed, truncate(err.Error(), 255)
		s.logger.Warn("reconciliation failed", zap.String("day", r.Day.Format(time.DateOnly)),
			zap.String("kind", r.Kind), zap.Error(err))
	}
	// recorded even when ctx is done: the day and kind must run again
	fctx, fcancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer fcancel()
	if err := s.dao.FinishRun(s.db(fctx), r); err != nil {
		s.logger.Warn("record reconciliation", zap.Uint64("run", r.ID), zap.Error(err))
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// finding is one issue a run found.
type finding struct {
	issue, key   string
	orderID      uint64
	tradeNo      string
	ours, theirs any
}

// window is the instants a run of day reads: the day before to the day
// after, so a pair split by midnight is found.
func (s *Service) window(day time.Time) (start, end time.Time) {
	start, _ = s.Bounds(day.AddDate(0, 0, -1))
	_, end = s.Bounds(day.AddDate(0, 0, 1))
	return start, end
}

func (s *Service) run(ctx context.Context, r *entity.ReconRun) error {
	var (
		found   []finding
		matched int64
		err     error
	)
	switch r.Kind {
	case entity.ReconProvider:
		found, matched, err = s.compareProvider(ctx, r.Day)
	default:
		found, matched, err = s.comparePlatform(ctx, r.Day)
	}
	if err != nil {
		return err
	}
	r.Matched, r.Issues = matched, int64(len(found))
	r.Cleared, err = s.keep(ctx, r, found)
	return err
}

// OrderView is our side of an issue.
type OrderView struct {
	OrderID    string     `json:"order_id"`
	UserID     string     `json:"user_id"`
	Status     string     `json:"status"`
	Amount     int64      `json:"amount"`
	Credits    int64      `json:"credits"`
	TradeNo    string     `json:"trade_no,omitempty"`
	PaidAt     *time.Time `json:"paid_at,omitempty"`
	CreditedAt *time.Time `json:"credited_at,omitempty"`
}

func orderView(o *entity.PaymentOrder) *OrderView {
	if o == nil {
		return nil
	}
	return &OrderView{OrderID: strconv.FormatUint(o.ID, 10), UserID: strconv.FormatUint(o.UserID, 10), Status: o.Status,
		Amount: o.Amount, Credits: o.Credits, TradeNo: o.ProviderTradeNo, PaidAt: o.PaidAt, CreditedAt: o.CreditedAt}
}

// pair is one key's records on each side, with the days they fall on.
type pair[O, T any] struct {
	ours           O
	theirs         T
	oursDay, thDay *time.Time
}

// pairs indexes both sides by key; keys is the keys with a record on day,
// in the order first seen.
func pairs[O, T any](day time.Time, ours []O, theirs []T, oKey func(O) (string, time.Time),
	tKey func(T) (string, time.Time), dayOf func(time.Time) time.Time) (map[string]*pair[O, T], []string) {
	all := map[string]*pair[O, T]{}
	var keys []string
	get := func(k string) *pair[O, T] {
		p, ok := all[k]
		if !ok {
			p = &pair[O, T]{}
			all[k] = p
		}
		return p
	}
	seen := map[string]bool{}
	note := func(k string, d time.Time) {
		if d.Equal(day) && !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	for _, o := range ours {
		k, at := oKey(o)
		d := dayOf(at)
		p := get(k)
		p.ours, p.oursDay = o, &d
		note(k, d)
	}
	for _, t := range theirs {
		k, at := tKey(t)
		d := dayOf(at)
		p := get(k)
		p.theirs, p.thDay = t, &d
		note(k, d)
	}
	return all, keys
}

// earlier reports whether day is the earlier day of a matched pair: each
// pair is checked once, by the run of its earlier day.
func earlier(day time.Time, a, b *time.Time) bool {
	first := *a
	if b.Before(first) {
		first = *b
	}
	return first.Equal(day)
}

// compareProvider compares the provider's statement with our paid orders: by
// trade number, the provider's paid trades against the orders paid with
// them.
func (s *Service) compareProvider(ctx context.Context, day time.Time) ([]finding, int64, error) {
	start, end := s.window(day)
	lines, err := s.provider.Statement(ctx, start, end)
	if err != nil {
		return nil, 0, errors.Wrap(err, "provider statement")
	}
	charged := lines[:0:0]
	for _, l := range lines {
		if l.Status == orders.TradePaid {
			charged = append(charged, l)
		}
	}
	paid, err := s.dao.OrdersPaidIn(s.db(ctx), start, end)
	if err != nil {
		return nil, 0, err
	}
	all, keys := pairs(day, paid, charged,
		func(o *entity.PaymentOrder) (string, time.Time) { return o.ProviderTradeNo, *o.PaidAt },
		func(l orders.StatementLine) (string, time.Time) { return l.TradeNo, l.ChargedAt }, s.DayOf)

	// the orders of charges we have no payment for, to show their status
	var ids []uint64
	for _, k := range keys {
		if p := all[k]; p.oursDay == nil {
			ids = append(ids, p.theirs.OrderID)
		}
	}
	unpaid, err := s.dao.OrdersByID(s.db(ctx), ids)
	if err != nil {
		return nil, 0, err
	}
	byID := map[uint64]*entity.PaymentOrder{}
	for _, o := range unpaid {
		byID[o.ID] = o
	}

	var found []finding
	var matched int64
	for _, k := range keys {
		p := all[k]
		switch {
		case p.oursDay == nil:
			found = append(found, finding{issue: IssueNotPaidHere, key: k, orderID: p.theirs.OrderID, tradeNo: k,
				ours: orderView(byID[p.theirs.OrderID]), theirs: p.theirs})
		case p.thDay == nil:
			found = append(found, finding{issue: IssueNotOnStatement, key: k, orderID: p.ours.ID, tradeNo: k,
				ours: orderView(p.ours)})
		case !earlier(day, p.oursDay, p.thDay):
		case p.ours.Amount != p.theirs.Amount:
			found = append(found, finding{issue: IssueAmountDiffers, key: k, orderID: p.ours.ID, tradeNo: k,
				ours: orderView(p.ours), theirs: p.theirs})
		default:
			matched++
		}
	}
	return found, matched, nil
}

// comparePlatform compares our credited orders with platform's deposits, by order
// ID, and finds the paid orders still waiting for their credit.
func (s *Service) comparePlatform(ctx context.Context, day time.Time) ([]finding, int64, error) {
	start, end := s.window(day)
	deps, err := s.deposits.Deposits(ctx, day.AddDate(0, 0, -1), day.AddDate(0, 0, 1))
	if err != nil {
		return nil, 0, errors.Wrap(err, "platform deposits")
	}
	credited, err := s.dao.OrdersCreditedIn(s.db(ctx), start, end)
	if err != nil {
		return nil, 0, err
	}
	all, keys := pairs(day, credited, deps,
		func(o *entity.PaymentOrder) (string, time.Time) { return strconv.FormatUint(o.ID, 10), *o.CreditedAt },
		func(d platformclient.Deposit) (string, time.Time) { return d.OrderID, d.CreatedAt }, s.DayOf)

	// the orders of deposits with no credited order, to show their status
	var ids []uint64
	for _, k := range keys {
		if p := all[k]; p.oursDay == nil {
			if id, err := strconv.ParseUint(k, 10, 64); err == nil {
				ids = append(ids, id)
			}
		}
	}
	others, err := s.dao.OrdersByID(s.db(ctx), ids)
	if err != nil {
		return nil, 0, err
	}
	byID := map[string]*entity.PaymentOrder{}
	for _, o := range others {
		byID[strconv.FormatUint(o.ID, 10)] = o
	}

	var found []finding
	var matched int64
	id := func(k string) uint64 { n, _ := strconv.ParseUint(k, 10, 64); return n }
	for _, k := range keys {
		p := all[k]
		switch {
		case p.oursDay == nil:
			found = append(found, finding{issue: IssueNoCreditedOrder, key: k, orderID: id(k),
				ours: orderView(byID[k]), theirs: p.theirs})
		case p.thDay == nil:
			found = append(found, finding{issue: IssueNoDeposit, key: k, orderID: p.ours.ID, ours: orderView(p.ours)})
		case !earlier(day, p.oursDay, p.thDay):
		case p.ours.Credits != p.theirs.Amount:
			found = append(found, finding{issue: IssueCreditsDiffer, key: k, orderID: p.ours.ID,
				ours: orderView(p.ours), theirs: p.theirs})
		default:
			matched++
		}
	}

	dayStart, dayEnd := s.Bounds(day)
	stuck, err := s.dao.OrdersStuckPaid(s.db(ctx), dayStart, dayEnd, s.now().Add(-stuckAfter))
	if err != nil {
		return nil, 0, err
	}
	for _, o := range stuck {
		found = append(found, finding{issue: IssueNotCredited, key: strconv.FormatUint(o.ID, 10), orderID: o.ID,
			tradeNo: o.ProviderTradeNo, ours: orderView(o)})
	}
	return found, matched, nil
}

// keep saves what run r found as the issues of its day and kind, in one
// transaction: a new issue opens; one found again keeps its status (a
// resolved one stays resolved), takes the latest values, and reopens if it
// had cleared; an open one not found again clears. It answers how many
// cleared.
func (s *Service) keep(ctx context.Context, r *entity.ReconRun, found []finding) (int64, error) {
	var cleared int64
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		items, err := s.dao.Items(tx, r.Day, r.Kind, true)
		if err != nil {
			return err
		}
		existing := map[string]*entity.ReconItem{}
		for _, it := range items {
			existing[it.Issue+"\x00"+it.ItemKey] = it
		}
		now := s.now()
		for _, f := range found {
			ours, err := jsonOf(f.ours)
			if err != nil {
				return err
			}
			theirs, err := jsonOf(f.theirs)
			if err != nil {
				return err
			}
			k := f.issue + "\x00" + f.key
			it := existing[k]
			delete(existing, k)
			if it == nil {
				it = &entity.ReconItem{Day: r.Day, Kind: r.Kind, Issue: f.issue, ItemKey: f.key, Status: entity.ItemOpen,
					FirstRunID: r.ID, CreatedAt: now}
			}
			if it.Status == entity.ItemCleared {
				it.Status = entity.ItemOpen
			}
			it.OrderID, it.TradeNo, it.Ours, it.Theirs, it.LastRunID, it.UpdatedAt = f.orderID, f.tradeNo, ours, theirs, r.ID, now
			if err := s.dao.SaveItem(tx, it); err != nil {
				return err
			}
		}
		for _, it := range existing {
			if it.Status != entity.ItemOpen {
				continue
			}
			it.Status, it.LastRunID, it.UpdatedAt = entity.ItemCleared, r.ID, now
			if err := s.dao.SaveItem(tx, it); err != nil {
				return err
			}
			cleared++
		}
		return nil
	})
	return cleared, err
}

// jsonOf is v as JSON; nil (or a nil pointer) is JSON null.
func jsonOf(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), errors.WithStack(err)
}

// Resolve resolves an open issue with a note. Resolving one already
// resolved is a conflict; a cleared one needs no resolving.
func (s *Service) Resolve(ctx context.Context, id uint64, note, by string) (*entity.ReconItem, error) {
	var out *entity.ReconItem
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		it, err := s.dao.FindItemForUpdate(tx, id)
		if err != nil {
			return err
		}
		if it == nil {
			return errorx.NotFoundError
		}
		if it.Status != entity.ItemOpen {
			return errorx.Errorf(errorx.ErrorCodeConflict, "the issue is "+it.Status)
		}
		now := s.now()
		it.Status, it.Note, it.ResolvedBy, it.ResolvedAt, it.UpdatedAt = entity.ItemResolved, note, by, &now, now
		out = it
		return s.dao.SaveItem(tx, it)
	})
	return out, err
}

// Runs lists runs, newest first.
func (s *Service) Runs(ctx context.Context, f recond.RunFilter) ([]*entity.ReconRun, int64, error) {
	return s.dao.ListRuns(s.db(ctx), f)
}

// Run is one run.
func (s *Service) Run(ctx context.Context, id uint64) (*entity.ReconRun, error) {
	r, err := s.dao.FindRun(s.db(ctx), id)
	if err == nil && r == nil {
		err = errorx.NotFoundError
	}
	return r, err
}

// Items is the issues of run id's day and kind as they stand now, of one
// status or all.
func (s *Service) Items(ctx context.Context, id uint64, status string) ([]*entity.ReconItem, error) {
	r, err := s.Run(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.dao.ListItems(s.db(ctx), r.Day, r.Kind, status)
}
