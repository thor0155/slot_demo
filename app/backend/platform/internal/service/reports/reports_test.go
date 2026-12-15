package reports

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"slotdemo/pkg/reportday"
	"slotdemo/platform/cmd/migrate/migration"
	"slotdemo/platform/internal/dao/reportd"
	"slotdemo/platform/internal/model/entity"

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

// testDB serves the container's connection as the service's MysqlDB.
type testDB struct {
	db.MysqlDB
	g *gorm.DB
}

func (d testDB) Session() *gorm.DB { return d.g.Session(&gorm.Session{NewDB: true}) }

var taipei, _ = time.LoadLocation("Asia/Taipei")

// fixture is an empty platform database and a report service whose clock
// the test sets.
type fixture struct {
	t   *testing.T
	g   *gorm.DB
	s   *Service
	now time.Time
	seq int
}

func newFixture(t *testing.T) *fixture {
	g := mysqlEnv.DB(t)
	for _, table := range []string{"wallet_ledger", "rounds", "wallets", "report_days", "report_player_daily", "report_wallet_daily"} {
		require.NoError(t, g.Exec("DELETE FROM "+table).Error)
	}
	f := &fixture{t: t, g: g}
	f.s = &Service{Calendar: reportday.Calendar{Loc: taipei}, mysql: testDB{g: g}, dao: reportd.NewReportDao(), closeAfter: time.Hour,
		logger: zap.NewNop(), now: func() time.Time { return f.now }}
	return f
}

// at is a time of a December 2026 day in Taipei.
func at(day, hour, min, sec int) time.Time {
	return time.Date(2026, 12, day, hour, min, sec, 0, taipei)
}

func date(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }

// span is the report days 2026-12-a to 2026-12-b.
func span(a, b int) Range { return Range{From: date(a), To: date(b)} }

func (f *fixture) entry(user uint64, typ string, amount int64, game string, t time.Time) {
	f.seq++
	ref, refType := fmt.Sprintf("x%d", f.seq), entity.RefAdmin
	if game != "" {
		ref, refType = game+":r", entity.RefRound
	}
	e := &entity.LedgerEntry{UserID: user, Type: typ, Amount: amount, RefType: refType, RefID: ref, GameCode: game,
		IdempotencyKey: fmt.Sprintf("k%d", f.seq), CreatedAt: t.UTC()}
	require.NoError(f.t, f.g.Create(e).Error)
}

func (f *fixture) round(user uint64, game string, t time.Time) {
	f.seq++
	r := &entity.Round{GameCode: game, RoundID: fmt.Sprintf("r%d", f.seq), UserID: user, Status: entity.RoundClosed,
		Mode: entity.RoundModeSettle, CreatedAt: t.UTC(), UpdatedAt: t.UTC()}
	require.NoError(f.t, f.g.Create(r).Error)
}

func (f *fixture) wallet(user uint64, t time.Time) {
	require.NoError(f.t, f.g.Create(&entity.Wallet{UserID: user, CreatedAt: t.UTC(), UpdatedAt: t.UTC()}).Error)
}

// play is the December 10th of the tests: two players, two games, a
// rollback, a free spin, a round over midnight, bonuses, a correction and a
// deposit, some entries near midnight in Taipei.
func (f *fixture) play() {
	f.wallet(1, at(10, 9, 0, 0))
	f.wallet(2, at(9, 20, 0, 0))
	// player 1, g1: a round won, a round of calls with a debit rolled back, a free spin
	f.round(1, "g1", at(10, 10, 0, 0))
	f.entry(1, entity.LedgerBet, -100, "g1", at(10, 10, 0, 0))
	f.entry(1, entity.LedgerPayout, 250, "g1", at(10, 10, 0, 0))
	f.round(1, "g1", at(10, 11, 0, 0))
	f.entry(1, entity.LedgerBet, -50, "g1", at(10, 11, 0, 0))
	f.entry(1, entity.LedgerBet, -30, "g1", at(10, 11, 0, 5))
	f.entry(1, entity.LedgerBetRollback, 30, "g1", at(10, 11, 1, 0))
	f.round(1, "g1", at(10, 12, 0, 0))
	f.entry(1, entity.LedgerPayout, 40, "g1", at(10, 12, 0, 0))
	// player 2, g2: a round started just before midnight, paid just after
	f.round(2, "g2", at(10, 23, 59, 30))
	f.entry(2, entity.LedgerBet, -100, "g2", at(10, 23, 59, 30))
	f.entry(2, entity.LedgerPayout, 500, "g2", at(11, 0, 0, 10))
	// the 10th in Taipei, the 9th in UTC
	f.entry(1, entity.LedgerSignupBonus, 1000, "", at(10, 1, 0, 0))
	f.entry(2, entity.LedgerBonus, 200, "", at(10, 15, 0, 0))
	f.entry(1, entity.LedgerAdminAdjust, -70, "", at(10, 16, 0, 0))
	f.entry(1, entity.LedgerDeposit, 5000, "", at(10, 17, 0, 0))
	// the 11th in Taipei, still the 10th in UTC
	f.entry(2, entity.LedgerDeposit, 900, "", at(11, 0, 30, 0))
}

func (f *fixture) rebuild(days ...int) {
	for _, d := range days {
		_, err := f.s.Rebuild(context.Background(), date(d), false)
		require.NoError(f.t, err)
	}
}

func TestFigures(t *testing.T) {
	f := newFixture(t)
	f.play()
	f.now = at(12, 9, 0, 0)
	f.rebuild(10, 11)
	ctx := context.Background()

	days, err := f.s.Summary(ctx, span(10, 11), GroupDay)
	require.NoError(t, err)
	want10 := Period{Period: "2026-12-10", Figures: Figures{Bets: 250, Wins: 290, GGR: -40, RTP: 290.0 / 250, Rounds: 4, Players: 2},
		Bonuses: 1200, NGR: -1240, Adjustments: -70, Deposits: 5000, NewWallets: 1, Closed: true}
	// the round's win counts on the 11th, which has no round started: no active player
	want11 := Period{Period: "2026-12-11", Figures: Figures{Wins: 500, GGR: -500}, NGR: -500, Deposits: 900, Closed: true}
	assert.Equal(t, []Period{want10, want11}, days, "by day")

	month, err := f.s.Summary(ctx, span(1, 31), GroupMonth)
	require.NoError(t, err)
	// a month's players are counted once; it is not closed while days of it are not
	require.Len(t, month, 1)
	assert.EqualValues(t, 250, month[0].Bets)
	assert.EqualValues(t, 790, month[0].Wins)
	assert.EqualValues(t, 2, month[0].Players)
	assert.EqualValues(t, 4, month[0].Rounds)
	assert.False(t, month[0].Closed)

	games, err := f.s.Games(ctx, span(10, 11))
	require.NoError(t, err)
	require.Len(t, games, 2)
	assert.Equal(t, "g1", games[0].GameCode)
	assert.EqualValues(t, 150, games[0].Bets)
	assert.EqualValues(t, 290, games[0].Wins)
	assert.EqualValues(t, 3, games[0].Rounds)
	assert.Equal(t, "g2", games[1].GameCode)
	assert.EqualValues(t, 100, games[1].Bets)
	assert.EqualValues(t, 500, games[1].Wins)
	assert.EqualValues(t, 1, games[1].Players)

	top, err := f.s.Players(ctx, span(10, 11), "ggr", 10)
	require.NoError(t, err)
	require.Len(t, top, 2)
	assert.Equal(t, "1", top[0].UserID)
	assert.EqualValues(t, -140, top[0].GGR)
	assert.Equal(t, "2", top[1].UserID)
	assert.EqualValues(t, -400, top[1].GGR)
	top, _ = f.s.Players(ctx, span(10, 11), "wins", 1)
	require.Len(t, top, 1, "players by wins")
	assert.Equal(t, "2", top[0].UserID)

	deps, err := f.s.Deposits(ctx, span(10, 10), "", 10)
	require.NoError(t, err)
	require.Len(t, deps.Deposits, 1)
	assert.EqualValues(t, 5000, deps.Deposits[0].Amount)
	assert.Equal(t, "1", deps.Deposits[0].UserID)
	assert.Empty(t, deps.NextAfter)
	// page by page, each entry once
	var seen []string
	after := ""
	for {
		p, err := f.s.Deposits(ctx, span(10, 11), after, 1)
		require.NoError(t, err)
		for _, d := range p.Deposits {
			seen = append(seen, d.LedgerID)
		}
		if p.NextAfter == "" {
			break
		}
		after = p.NextAfter
	}
	all, err := f.s.Deposits(ctx, span(10, 11), "", MaxDeposits)
	require.NoError(t, err)
	var ids []string
	for _, d := range all.Deposits {
		ids = append(ids, d.LedgerID)
	}
	assert.GreaterOrEqual(t, len(seen), 2)
	assert.Equal(t, ids, seen, "page by page, each entry once")
	for _, bad := range []struct {
		after string
		limit int
	}{{"x", 10}, {"", 0}, {"", MaxDeposits + 1}} {
		_, err := f.s.Deposits(ctx, span(10, 10), bad.after, bad.limit)
		assert.Error(t, err, "deposits %+v", bad)
	}
}

func rows(t *testing.T, g *gorm.DB, day time.Time) []entity.ReportPlayerDaily {
	var out []entity.ReportPlayerDaily
	require.NoError(t, g.Where("day = ?", day).Order("user_id, game_code").Find(&out).Error)
	return out
}

func TestRebuildIsRepeatableAndClosedDaysStay(t *testing.T) {
	f := newFixture(t)
	f.play()
	f.now = at(10, 23, 0, 0) // the day is not over
	r, err := f.s.Rebuild(context.Background(), date(10), false)
	require.NoError(t, err)
	assert.Equal(t, entity.ReportOpen, r.Status)
	first := rows(t, f.g, date(10))
	f.rebuild(10)
	second := rows(t, f.g, date(10))
	assert.Len(t, first, 2)
	assert.Equal(t, first, second, "rebuilt twice")

	// an hour after the day ended it closes; the worker leaves it then
	f.now = at(11, 1, 0, 0)
	r, _ = f.s.Rebuild(context.Background(), date(10), false)
	assert.Equal(t, entity.ReportClosed, r.Status)
	f.entry(3, entity.LedgerBet, -1000, "g1", at(10, 20, 0, 0)) // a fix to the data
	f.round(3, "g1", at(10, 20, 0, 0))
	f.s.Run(context.Background())
	r, _ = f.s.Rebuild(context.Background(), date(10), false)
	assert.True(t, r.Skipped, "a closed day changed: %+v", r)
	assert.EqualValues(t, 250, r.Bets)
	got, err := f.s.RebuildRange(context.Background(), span(10, 10))
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.EqualValues(t, 1250, got[0].Bets)
	assert.Equal(t, entity.ReportClosed, got[0].Status)
	assert.EqualValues(t, 3, got[0].Players)
	_, err = f.s.RebuildRange(context.Background(), span(10, 12))
	assert.Error(t, err, "a day after today was rebuilt")
}

// After a stop of days, the next run rebuilds and closes the days between.
func TestRunCatchesUpAfterAStop(t *testing.T) {
	f := newFixture(t)
	f.entry(1, entity.LedgerDeposit, 100, "", at(5, 12, 0, 0))
	f.now = at(5, 13, 0, 0)
	f.s.Run(context.Background()) // the 5th, open
	f.entry(1, entity.LedgerDeposit, 200, "", at(5, 20, 0, 0))
	f.round(1, "g1", at(7, 9, 0, 0))
	f.entry(1, entity.LedgerBet, -300, "g1", at(7, 9, 0, 0))

	f.now = at(9, 10, 0, 0) // back four days later
	due, err := f.s.Due(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []time.Time{date(5), date(6), date(7), date(8), date(9)}, due)
	f.s.Run(context.Background())
	var list []entity.ReportDay
	f.g.Order("day").Find(&list)
	status := ""
	for _, d := range list {
		status += d.Day.Format("02") + ":" + d.Status + " "
	}
	assert.Equal(t, "05:closed 06:closed 07:closed 08:closed 09:open ", status)
	sum, _ := f.s.Summary(context.Background(), span(5, 7), GroupDay)
	require.Len(t, sum, 3)
	assert.EqualValues(t, 300, sum[0].Deposits)
	assert.EqualValues(t, 300, sum[2].Bets)
	assert.EqualValues(t, 1, sum[2].Players)
}

// The first run starts at the day of the first ledger entry, or today.
func TestFirstRun(t *testing.T) {
	f := newFixture(t)
	f.now = at(9, 10, 0, 0)
	due, _ := f.s.Due(context.Background())
	assert.Equal(t, []time.Time{date(9)}, due, "an empty ledger")
	f.entry(1, entity.LedgerDeposit, 100, "", at(7, 0, 10, 0))
	due, _ = f.s.Due(context.Background())
	assert.Equal(t, []time.Time{date(7), date(8), date(9)}, due, "from the first entry")
}
