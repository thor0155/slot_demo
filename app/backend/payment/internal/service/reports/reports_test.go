package reports

// The cash report against a real MySQL (go-framework testenv), with the
// service's migrations. Skipped with -short or without Docker.

import (
	"context"
	"os"
	"testing"
	"time"

	"slotdemo/payment/cmd/migrate/migration"
	"slotdemo/payment/internal/dao/reportd"
	"slotdemo/payment/internal/model/entity"
	"slotdemo/pkg/reportday"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

type fixture struct {
	t   *testing.T
	g   *gorm.DB
	s   *Service
	now time.Time
}

func newFixture(t *testing.T) *fixture {
	g := mysqlEnv.DB(t)
	for _, table := range []string{"payment_orders", "report_days", "report_payment_daily"} {
		require.NoError(t, g.Exec("DELETE FROM "+table).Error)
	}
	f := &fixture{t: t, g: g}
	f.s = &Service{Calendar: reportday.Calendar{Loc: taipei}, mysql: testDB{g: g}, dao: reportd.NewReportDao(),
		closeAfter: time.Hour, logger: zap.NewNop(), now: func() time.Time { return f.now }}
	return f
}

// at is a time of a December 2026 day in Taipei.
func at(day, hour, min, sec int) time.Time {
	return time.Date(2026, 12, day, hour, min, sec, 0, taipei)
}

func date(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }

func span(a, b int) reportday.Range { return reportday.Range{From: date(a), To: date(b)} }

// order adds an order of pack created at created; paid and credited are
// set when given.
func (f *fixture) order(pack string, amount int64, status string, created time.Time, paid, credited *time.Time) {
	f.t.Helper()
	o := &entity.PaymentOrder{UserID: 1, PackCode: pack, Amount: amount, Credits: amount * 1000, Status: status,
		Provider: "mock", CreatedAt: created, UpdatedAt: created, PaidAt: paid, CreditedAt: credited}
	require.NoError(f.t, f.g.Create(o).Error)
}

func ptr(t time.Time) *time.Time { return &t }

// A day's orders: created, failed and expired by creation; paid by
// payment; credited by credit, each near midnight in Taipei.
func TestPayments(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// day 10: two packs paid and credited
	f.order("pack_100", 100, entity.OrderCredited, at(10, 9, 0, 0), ptr(at(10, 9, 1, 0)), ptr(at(10, 9, 1, 1)))
	f.order("pack_500", 500, entity.OrderCredited, at(10, 10, 0, 0), ptr(at(10, 10, 1, 0)), ptr(at(10, 10, 1, 1)))
	// created on 10, paid just before midnight, credited just after: 11
	f.order("pack_100", 100, entity.OrderCredited, at(10, 23, 50, 0), ptr(at(10, 23, 59, 59)), ptr(at(11, 0, 0, 0)))
	// created on 10, paid on 11 (a late payment), still waiting for its credit
	f.order("pack_100", 100, entity.OrderPaid, at(10, 23, 55, 0), ptr(at(11, 0, 20, 0)), nil)
	f.order("pack_100", 100, entity.OrderFailed, at(10, 11, 0, 0), nil, nil)
	f.order("pack_500", 500, entity.OrderExpired, at(10, 12, 0, 0), nil, nil)
	f.order("pack_100", 100, entity.OrderPending, at(11, 8, 0, 0), nil, nil)

	f.now = at(12, 2, 0, 0) // 10 and 11 closed
	for _, d := range []int{10, 11} {
		_, err := f.s.Rebuild(ctx, date(d), false)
		require.NoError(t, err)
	}
	days, err := f.s.Payments(ctx, span(9, 11), reportday.GroupDay, false)
	require.NoError(t, err)
	want := []Cash{
		{Period: "2026-12-09"},
		{Period: "2026-12-10", Created: 6, Paid: 3, PaidAmount: 700, Credited: 2, CreditedCredits: 600000, Failed: 1, Expired: 1, Closed: true},
		{Period: "2026-12-11", Created: 1, Paid: 1, PaidAmount: 100, Credited: 1, CreditedCredits: 100000, Closed: true},
	}
	assert.Equal(t, want, days, "by day")
	month, _ := f.s.Payments(ctx, span(1, 31), reportday.GroupMonth, false)
	require.Len(t, month, 1)
	assert.EqualValues(t, 800, month[0].PaidAmount)
	assert.EqualValues(t, 7, month[0].Created)
	assert.False(t, month[0].Closed)
	packs, _ := f.s.Payments(ctx, span(10, 10), reportday.GroupDay, true)
	require.Len(t, packs, 2)
	assert.Equal(t, "pack_100", packs[0].PackCode)
	assert.EqualValues(t, 4, packs[0].Created)
	assert.EqualValues(t, 200, packs[0].PaidAmount)
	assert.Equal(t, "pack_500", packs[1].PackCode)
	assert.EqualValues(t, 1, packs[1].Expired)
	assert.EqualValues(t, 500, packs[1].PaidAmount)

	// a closed day stays as it was, unless rebuilt by hand
	f.order("pack_100", 100, entity.OrderFailed, at(10, 13, 0, 0), nil, nil)
	r, _ := f.s.Rebuild(ctx, date(10), false)
	assert.True(t, r.Skipped, "closed day %+v", r)
	assert.EqualValues(t, 6, r.Created)
	got, err := f.s.RebuildRange(ctx, span(10, 10))
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.EqualValues(t, 7, got[0].Created)
	_, err = f.s.RebuildRange(ctx, span(10, 13))
	assert.Error(t, err, "a day after today was rebuilt")
}

// After a stop, a run catches up the days in between and closes them; the
// first run starts at the first order's day.
func TestRunCatchesUp(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.now = at(7, 12, 0, 0)
	f.s.Run(ctx)
	var n int64
	f.g.Model(&entity.ReportDay{}).Count(&n)
	assert.EqualValues(t, 1, n, "no orders: one day")
	f.g.Exec("DELETE FROM report_days")
	f.order("pack_100", 100, entity.OrderCredited, at(5, 9, 0, 0), ptr(at(5, 9, 1, 0)), ptr(at(5, 9, 1, 1)))
	f.s.Run(ctx)
	var days []entity.ReportDay
	f.g.Order("day").Find(&days)
	require.Len(t, days, 3, "first run")
	assert.Equal(t, entity.ReportClosed, days[0].Status)
	assert.EqualValues(t, 100, days[0].PaidAmount)
	assert.Equal(t, entity.ReportOpen, days[2].Status)
	f.now = at(10, 3, 0, 0)
	f.s.Run(ctx)
	f.g.Order("day").Find(&days)
	require.Len(t, days, 6, "after a stop")
	assert.Equal(t, entity.ReportClosed, days[2].Status)
	assert.Equal(t, entity.ReportClosed, days[4].Status)
}
