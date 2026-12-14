package recon

// Reconciliation against a real MySQL (go-framework testenv), with a made-up
// provider statement and made-up platform deposits. Skipped with -short or
// without Docker.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"testing"
	"time"

	"slotdemo/payment/cmd/migrate/migration"
	"slotdemo/payment/internal/dao/recond"
	"slotdemo/payment/internal/model/entity"
	"slotdemo/payment/internal/service/orders"
	"slotdemo/payment/internal/service/platformclient"
	"slotdemo/pkg/reportday"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/testenv"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var mysqlEnv = testenv.MySQL{Init: func(g *gorm.DB) error {
	return gormigrate.New(g, gormigrate.DefaultOptions, migration.GetGormMigrations()).Migrate()
}}

func TestMain(m *testing.M) {
	code := m.Run()
	mysqlEnv.Stop()
	os.Exit(code)
}

type testDB struct {
	db.MysqlDB
	g *gorm.DB
}

func (d testDB) Session() *gorm.DB { return d.g.Session(&gorm.Session{NewDB: true}) }

var taipei, _ = time.LoadLocation("Asia/Taipei")

// statement is the provider: its trades, of which Statement answers those
// of a span.
type statement struct {
	lines []orders.StatementLine
	err   error
}

func (p *statement) Name() string    { return orders.MockName }
func (p *statement) AckBody() string { return "1|OK" }
func (p *statement) CreatePayment(context.Context, *entity.PaymentOrder) (string, error) {
	return "", errors.New("unused")
}
func (p *statement) ParseNotify(*http.Request) (*orders.Notify, error) {
	return nil, errors.New("unused")
}
func (p *statement) Query(context.Context, *entity.PaymentOrder) (*orders.Trade, error) {
	return nil, errors.New("unused")
}
func (p *statement) Statement(_ context.Context, from, to time.Time) ([]orders.StatementLine, error) {
	var out []orders.StatementLine
	for _, l := range p.lines {
		if !l.ChargedAt.Before(from) && l.ChargedAt.Before(to) {
			out = append(out, l)
		}
	}
	return out, p.err
}

// ledger is platform: its deposits, of which Deposits answers those of
// report days.
type ledger struct {
	cal  reportday.Calendar
	deps []platformclient.Deposit
	err  error
}

func (l *ledger) Deposits(_ context.Context, from, to time.Time) ([]platformclient.Deposit, error) {
	var out []platformclient.Deposit
	for _, d := range l.deps {
		if day := l.cal.DayOf(d.CreatedAt); !day.Before(from) && !day.After(to) {
			out = append(out, d)
		}
	}
	return out, l.err
}

type fixture struct {
	t        *testing.T
	g        *gorm.DB
	s        *Service
	provider *statement
	platform *ledger
	now      time.Time
}

func newFixture(t *testing.T) *fixture {
	g := mysqlEnv.DB(t)
	for _, table := range []string{"payment_orders", "recon_runs", "recon_items"} {
		if err := g.Exec("DELETE FROM " + table).Error; err != nil {
			t.Fatal(err)
		}
	}
	cal := reportday.Calendar{Loc: taipei}
	f := &fixture{t: t, g: g, provider: &statement{}, platform: &ledger{cal: cal}}
	f.s = &Service{Calendar: cal, mysql: testDB{g: g}, dao: recond.NewReconDao(), provider: f.provider,
		deposits: f.platform, timeout: time.Minute, logger: zap.NewNop(), now: func() time.Time { return f.now }}
	return f
}

func at(day, hour, min, sec int) time.Time {
	return time.Date(2026, 12, day, hour, min, sec, 0, taipei)
}

func date(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }

func ptr(t time.Time) *time.Time { return &t }

// order adds an order of 100 (1,000 credits).
func (f *fixture) order(status, trade string, paid, credited *time.Time) *entity.PaymentOrder {
	f.t.Helper()
	created := at(9, 0, 0, 0)
	if paid != nil {
		created = paid.Add(-time.Minute)
	}
	o := &entity.PaymentOrder{UserID: 1, PackCode: "pack_100", Amount: 100, Credits: 100000, Status: status,
		Provider: "mock", ProviderTradeNo: trade, PaidAt: paid, CreditedAt: credited, CreatedAt: created, UpdatedAt: created}
	if err := f.g.Create(o).Error; err != nil {
		f.t.Fatal(err)
	}
	return o
}

func (f *fixture) charge(o *entity.PaymentOrder, trade string, amount int64, status string, at time.Time) {
	f.provider.lines = append(f.provider.lines, orders.StatementLine{TradeNo: trade, OrderID: o.ID, Amount: amount,
		Status: status, ChargedAt: at})
}

func (f *fixture) deposit(orderID uint64, amount int64, at time.Time) {
	f.platform.deps = append(f.platform.deps, platformclient.Deposit{OrderID: strconv.FormatUint(orderID, 10),
		UserID: "1", Amount: amount, LedgerID: strconv.FormatInt(int64(len(f.platform.deps)+1), 10), CreatedAt: at})
}

func (f *fixture) reconcile(day int, kind string) *entity.ReconRun {
	f.t.Helper()
	r, err := f.s.Reconcile(context.Background(), date(day), kind, "admin:1")
	if err != nil {
		f.t.Fatal(err)
	}
	if r.Status != entity.RunDone {
		f.t.Fatalf("run %+v", r)
	}
	return r
}

// issues is "issue key status" of a day and kind, sorted.
func (f *fixture) issues(day int, kind string) []string {
	f.t.Helper()
	items, err := f.s.dao.ListItems(f.g, date(day), kind, "")
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, it := range items {
		out = append(out, it.Issue+" "+it.ItemKey+" "+it.Status)
	}
	sort.Strings(out)
	return out
}

func (f *fixture) item(day int, kind, issue string) *entity.ReconItem {
	f.t.Helper()
	items, _ := f.s.dao.ListItems(f.g, date(day), kind, "")
	for _, it := range items {
		if it.Issue == issue {
			return it
		}
	}
	f.t.Fatalf("no %s issue", issue)
	return nil
}

func (f *fixture) keyed(day int, kind, issue, key string) *entity.ReconItem {
	f.t.Helper()
	items, _ := f.s.dao.ListItems(f.g, date(day), kind, "")
	for _, it := range items {
		if it.Issue == issue && it.ItemKey == key {
			return it
		}
	}
	f.t.Fatalf("no %s issue %s", issue, key)
	return nil
}

func TestProviderRun(t *testing.T) {
	f := newFixture(t)
	f.now = at(11, 1, 30, 0)
	matched := f.order(entity.OrderCredited, "T1", ptr(at(10, 12, 0, 1)), nil)
	f.charge(matched, "T1", 100, orders.TradePaid, at(10, 12, 0, 0))
	// charged just before midnight, paid here just after: a match, checked
	// by the run of 10 only
	overMidnight := f.order(entity.OrderCredited, "T2", ptr(at(11, 0, 0, 0)), nil)
	f.charge(overMidnight, "T2", 100, orders.TradePaid, at(10, 23, 59, 59))
	// pay, lose the callback: charged, still pending here
	lost := f.order(entity.OrderPending, "", nil, nil)
	f.charge(lost, "T3", 100, orders.TradePaid, at(10, 13, 0, 0))
	// pay a wrong amount: charged 101, the order expired
	wrong := f.order(entity.OrderExpired, "", nil, nil)
	f.charge(wrong, "T4", 101, orders.TradePaid, at(10, 14, 0, 0))
	// paid here, not on the statement
	f.order(entity.OrderCredited, "T5", ptr(at(10, 15, 0, 0)), nil)
	// a failed trade charged nothing
	failed := f.order(entity.OrderFailed, "", nil, nil)
	f.charge(failed, "T6", 100, orders.TradeFailed, at(10, 16, 0, 0))
	// the same trade for two amounts
	differs := f.order(entity.OrderCredited, "T7", ptr(at(10, 17, 0, 0)), nil)
	f.charge(differs, "T7", 90, orders.TradePaid, at(10, 17, 0, 0))
	// another day's trade
	other := f.order(entity.OrderCredited, "T8", ptr(at(9, 12, 0, 0)), nil)
	f.charge(other, "T8", 100, orders.TradePaid, at(9, 12, 0, 0))

	r := f.reconcile(10, entity.ReconProvider)
	if r.Matched != 2 || r.Issues != 4 || r.Cleared != 0 {
		t.Fatalf("run %+v", r)
	}
	want := []string{"amount_differs T7 open", "not_on_statement T5 open", "not_paid_here T3 open", "not_paid_here T4 open"}
	if got := f.issues(10, entity.ReconProvider); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("issues %v", got)
	}
	if it := f.item(10, entity.ReconProvider, IssueAmountDiffers); it.OrderID != differs.ID || it.TradeNo != "T7" ||
		it.Ours == "null" || it.Theirs == "null" {
		t.Fatalf("item %+v", it)
	}
	if r := f.reconcile(11, entity.ReconProvider); r.Matched != 0 || r.Issues != 0 {
		t.Fatalf("the pair over midnight counted twice: %+v", r)
	}

	// T4 is resolved by an admin; T3's order is paid at last (the expiry
	// worker's query); the next run clears T3 and leaves T4 resolved
	t4 := f.keyed(10, entity.ReconProvider, IssueNotPaidHere, "T4")
	if _, err := f.s.Resolve(context.Background(), t4.ID, "refunded", "admin:1"); err != nil {
		t.Fatal(err)
	}
	f.g.Model(lost).Updates(map[string]any{"status": entity.OrderCredited, "provider_trade_no": "T3", "paid_at": at(10, 13, 30, 0)})
	r = f.reconcile(10, entity.ReconProvider)
	if r.Matched != 3 || r.Issues != 3 || r.Cleared != 1 {
		t.Fatalf("second run %+v", r)
	}
	want = []string{"amount_differs T7 open", "not_on_statement T5 open", "not_paid_here T3 cleared", "not_paid_here T4 resolved"}
	if got := f.issues(10, entity.ReconProvider); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("after the fix %v", got)
	}
	if got := f.keyed(10, entity.ReconProvider, IssueNotPaidHere, "T4"); got.Note != "refunded" || got.ResolvedBy != "admin:1" ||
		got.LastRunID != r.ID {
		t.Fatalf("resolved %+v", got)
	}
	// a resolved issue cannot be resolved again, nor a cleared one
	if _, err := f.s.Resolve(context.Background(), t4.ID, "again", "admin:1"); err == nil {
		t.Fatal("resolved twice")
	}
	if _, err := f.s.Resolve(context.Background(), f.keyed(10, entity.ReconProvider, IssueNotPaidHere, "T3").ID, "x", "admin:1"); err == nil {
		t.Fatal("a cleared issue resolved")
	}
	// the order turns out unpaid after all: T3 opens again
	f.g.Model(lost).Updates(map[string]any{"status": entity.OrderExpired, "provider_trade_no": "", "paid_at": nil})
	if r := f.reconcile(10, entity.ReconProvider); r.Issues != 4 {
		t.Fatalf("third run %+v", r)
	}
	if got := f.keyed(10, entity.ReconProvider, IssueNotPaidHere, "T3"); got.Status != entity.ItemOpen {
		t.Fatalf("reopened %+v", got)
	}
	want = []string{"amount_differs T7 open", "not_on_statement T5 open", "not_paid_here T3 open", "not_paid_here T4 resolved"}

	f.provider.err = errors.New("provider down")
	r, err := f.s.Reconcile(context.Background(), date(10), entity.ReconProvider, "admin:1")
	if err != nil || r.Status != entity.RunFailed || r.Error == "" {
		t.Fatalf("failed run %+v %v", r, err)
	}
	if got := f.issues(10, entity.ReconProvider); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("a failed run changed the issues: %v", got)
	}
}

func TestPlatformRun(t *testing.T) {
	f := newFixture(t)
	f.now = at(11, 1, 30, 0)
	matched := f.order(entity.OrderCredited, "T1", ptr(at(10, 9, 0, 0)), ptr(at(10, 9, 0, 1)))
	f.deposit(matched.ID, 100000, at(10, 9, 0, 1))
	// platform writes the deposit just before midnight, payment marks the
	// order credited just after
	overMidnight := f.order(entity.OrderCredited, "T2", ptr(at(10, 23, 59, 59)), ptr(at(11, 0, 0, 0)))
	f.deposit(overMidnight.ID, 100000, time.Date(2026, 12, 10, 23, 59, 59, 950_000_000, taipei))
	// credited here, nothing in platform
	noDeposit := f.order(entity.OrderCredited, "T3", ptr(at(10, 10, 0, 0)), ptr(at(10, 10, 0, 1)))
	// credited in platform, never marked credited here, and stuck paid
	unmarked := f.order(entity.OrderPaid, "T4", ptr(at(10, 11, 0, 0)), nil)
	f.deposit(unmarked.ID, 100000, at(10, 11, 0, 1))
	// different credits
	differs := f.order(entity.OrderCredited, "T5", ptr(at(10, 12, 0, 0)), ptr(at(10, 12, 0, 1)))
	f.deposit(differs.ID, 90000, at(10, 12, 0, 1))
	// paid 40 minutes ago: not stuck yet
	f.order(entity.OrderPaid, "T6", ptr(at(11, 0, 50, 0)), nil)

	r := f.reconcile(10, entity.ReconPlatform)
	if r.Matched != 2 || r.Issues != 4 {
		t.Fatalf("run %+v", r)
	}
	id := func(o *entity.PaymentOrder) string { return strconv.FormatUint(o.ID, 10) }
	want := []string{
		"credits_differ " + id(differs) + " open",
		"no_credited_order " + id(unmarked) + " open",
		"no_deposit " + id(noDeposit) + " open",
		"not_credited " + id(unmarked) + " open",
	}
	sort.Strings(want)
	if got := f.issues(10, entity.ReconPlatform); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("issues\n got  %v\n want %v", got, want)
	}
	if it := f.item(10, entity.ReconPlatform, IssueNoCreditedOrder); it.OrderID != unmarked.ID || it.Ours == "null" {
		t.Fatalf("no credited order %+v", it)
	}
	if r := f.reconcile(11, entity.ReconPlatform); r.Matched != 0 || r.Issues != 0 {
		t.Fatalf("day 11: %+v", r)
	}
}

// One run of a day and kind at a time; a run left running by a stopped
// process is failed by the next start.
func TestOneRunAtATime(t *testing.T) {
	f := newFixture(t)
	f.now = at(11, 2, 0, 0)
	ctx := context.Background()
	r, err := f.s.begin(ctx, date(10), entity.ReconProvider, "admin:1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Reconcile(ctx, date(10), entity.ReconProvider, "admin:2"); !errors.Is(err, RunningError) {
		t.Fatalf("second run: %v", err)
	}
	if _, err := f.s.Reconcile(ctx, date(10), entity.ReconPlatform, "admin:2"); err != nil {
		t.Fatalf("other kind: %v", err)
	}
	if _, err := f.s.Reconcile(ctx, date(12), entity.ReconPlatform, "admin:2"); err == nil {
		t.Fatal("a day after today")
	}
	f.now = f.now.Add(3 * time.Minute) // past twice the timeout
	got, err := f.s.Start(ctx, date(10), entity.ReconProvider, "admin:2")
	if err != nil || got.Status != entity.RunRunning {
		t.Fatalf("start %+v %v", got, err)
	}
	f.s.Wait()
	stale, _ := f.s.Run(ctx, r.ID)
	done, _ := f.s.Run(ctx, got.ID)
	if stale.Status != entity.RunFailed || stale.RunningKey != nil || done.Status != entity.RunDone {
		t.Fatalf("stale %+v, done %+v", stale, done)
	}
}

func TestScheduleDue(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	at130 := 90 * time.Minute
	days := func() string {
		d, err := f.s.Due(ctx, entity.ReconProvider, at130)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(d)
	}
	f.now = at(11, 1, 29, 0)
	if got := days(); got != fmt.Sprint([]time.Time{date(9)}) {
		t.Fatalf("before 01:30: %s", got)
	}
	f.now = at(11, 1, 30, 0)
	if got := days(); got != fmt.Sprint([]time.Time{date(10)}) {
		t.Fatalf("at 01:30: %s", got)
	}
	// the last scheduled run done was of 7: 8 to 10 are due
	f.g.Create(&entity.ReconRun{Day: date(7), Kind: entity.ReconProvider, Status: entity.RunDone,
		StartedBy: recond.ScheduleStarter, StartedAt: at(8, 1, 30, 0)})
	f.g.Create(&entity.ReconRun{Day: date(9), Kind: entity.ReconProvider, Status: entity.RunDone,
		StartedBy: "admin:1", StartedAt: at(10, 1, 30, 0)})
	// 9 failed 5 minutes ago: it waits, and 10 with it
	f.g.Create(&entity.ReconRun{Day: date(9), Kind: entity.ReconProvider, Status: entity.RunFailed,
		StartedBy: recond.ScheduleStarter, StartedAt: at(11, 1, 24, 0), FinishedAt: ptr(at(11, 1, 25, 0))})
	if got := days(); got != fmt.Sprint([]time.Time{date(8)}) {
		t.Fatalf("catching up: %s", got)
	}
	f.now = at(11, 1, 36, 0)
	if got := days(); got != fmt.Sprint([]time.Time{date(8), date(9), date(10)}) {
		t.Fatalf("retrying: %s", got)
	}
	f.s.Scheduled(ctx, at130)
	if got := days(); got != "[]" {
		t.Fatalf("after the schedule ran: %s", got)
	}
	if d, _ := f.s.Due(ctx, entity.ReconPlatform, at130); len(d) != 0 {
		t.Fatalf("platform: %v", d)
	}
}

// A day whose scheduled run fails is not skipped: the days after it wait
// for its retry.
func TestScheduleRetriesAFailedDay(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	at130 := 90 * time.Minute
	days := func() string {
		d, err := f.s.Due(ctx, entity.ReconProvider, at130)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(d)
	}
	f.g.Create(&entity.ReconRun{Day: date(7), Kind: entity.ReconProvider, Status: entity.RunDone,
		StartedBy: recond.ScheduleStarter, StartedAt: at(8, 1, 30, 0)})
	f.now = at(11, 2, 0, 0)
	f.provider.err = errors.New("provider down")
	f.platform.err = errors.New("platform down")
	f.s.Scheduled(ctx, at130)
	if got := days(); got != "[]" {
		t.Fatalf("waiting for the retry: %s", got)
	}
	var runs []entity.ReconRun
	f.g.Where("kind = ?", entity.ReconProvider).Order("day").Find(&runs)
	if len(runs) != 2 || !runs[1].Day.Equal(date(8)) || runs[1].Status != entity.RunFailed {
		t.Fatalf("runs: %+v", runs)
	}
	f.provider.err, f.platform.err = nil, nil
	f.now = at(11, 2, 10, 0)
	if got := days(); got != fmt.Sprint([]time.Time{date(8), date(9), date(10)}) {
		t.Fatalf("retrying: %s", got)
	}
	f.s.Scheduled(ctx, at130)
	if got := days(); got != "[]" {
		t.Fatalf("after the retry: %s", got)
	}
	var done int64
	f.g.Model(&entity.ReconRun{}).Where("kind = ? AND status = ? AND day > ?", entity.ReconProvider,
		entity.RunDone, date(7)).Count(&done)
	if done != 3 {
		t.Fatalf("days done: %d", done)
	}
}
