package reports

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"slotdemo/platform/cmd/migrate/migration"
	"slotdemo/platform/internal/dao/reportd"
	"slotdemo/platform/internal/model/entity"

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
		if err := g.Exec("DELETE FROM " + table).Error; err != nil {
			t.Fatal(err)
		}
	}
	f := &fixture{t: t, g: g}
	f.s = &Service{mysql: testDB{g: g}, dao: reportd.NewReportDao(), loc: taipei, closeAfter: time.Hour,
		logger: zap.NewNop(), now: func() time.Time { return f.now }}
	return f
}

// at is a time of a December 2026 day in Taipei.
func at(day, hour, min, sec int) time.Time {
	return time.Date(2026, 12, day, hour, min, sec, 0, taipei)
}

func date(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }

func (f *fixture) entry(user uint64, typ string, amount int64, game string, t time.Time) {
	f.seq++
	ref, refType := fmt.Sprintf("x%d", f.seq), entity.RefAdmin
	if game != "" {
		ref, refType = game+":r", entity.RefRound
	}
	e := &entity.LedgerEntry{UserID: user, Type: typ, Amount: amount, RefType: refType, RefID: ref, GameCode: game,
		IdempotencyKey: fmt.Sprintf("k%d", f.seq), CreatedAt: t.UTC()}
	if err := f.g.Create(e).Error; err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) round(user uint64, game string, t time.Time) {
	f.seq++
	r := &entity.Round{GameCode: game, RoundID: fmt.Sprintf("r%d", f.seq), UserID: user, Status: entity.RoundClosed,
		Mode: entity.RoundModeSettle, CreatedAt: t.UTC(), UpdatedAt: t.UTC()}
	if err := f.g.Create(r).Error; err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) wallet(user uint64, t time.Time) {
	if err := f.g.Create(&entity.Wallet{UserID: user, CreatedAt: t.UTC(), UpdatedAt: t.UTC()}).Error; err != nil {
		f.t.Fatal(err)
	}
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
		if _, err := f.s.Rebuild(context.Background(), date(d), false); err != nil {
			f.t.Fatal(err)
		}
	}
}

func TestFigures(t *testing.T) {
	f := newFixture(t)
	f.play()
	f.now = at(12, 9, 0, 0)
	f.rebuild(10, 11)
	ctx := context.Background()

	days, err := f.s.Summary(ctx, Range{date(10), date(11)}, GroupDay)
	if err != nil {
		t.Fatal(err)
	}
	want10 := Period{Period: "2026-12-10", Figures: Figures{Bets: 250, Wins: 290, GGR: -40, RTP: 290.0 / 250, Rounds: 4, Players: 2},
		Bonuses: 1200, NGR: -1240, Adjustments: -70, Deposits: 5000, NewWallets: 1, Closed: true}
	// the round's win counts on the 11th, which has no round started: no active player
	want11 := Period{Period: "2026-12-11", Figures: Figures{Wins: 500, GGR: -500}, NGR: -500, Deposits: 900, Closed: true}
	if len(days) != 2 || days[0] != want10 || days[1] != want11 {
		t.Fatalf("by day:\n got %+v\nwant %+v %+v", days, want10, want11)
	}

	month, err := f.s.Summary(ctx, Range{date(1), date(31)}, GroupMonth)
	if err != nil {
		t.Fatal(err)
	}
	// a month's players are counted once; it is not closed while days of it are not
	if len(month) != 1 || month[0].Bets != 250 || month[0].Wins != 790 || month[0].Players != 2 || month[0].Rounds != 4 ||
		month[0].Closed {
		t.Fatalf("by month: %+v", month)
	}

	games, err := f.s.Games(ctx, Range{date(10), date(11)})
	if err != nil {
		t.Fatal(err)
	}
	if len(games) != 2 || games[0].GameCode != "g1" || games[0].Bets != 150 || games[0].Wins != 290 || games[0].Rounds != 3 ||
		games[1].GameCode != "g2" || games[1].Bets != 100 || games[1].Wins != 500 || games[1].Players != 1 {
		t.Fatalf("games: %+v", games)
	}

	top, err := f.s.Players(ctx, Range{date(10), date(11)}, "ggr", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 2 || top[0].UserID != "1" || top[0].GGR != -140 || top[1].UserID != "2" || top[1].GGR != -400 {
		t.Fatalf("players by ggr: %+v", top)
	}
	if top, _ := f.s.Players(ctx, Range{date(10), date(11)}, "wins", 1); len(top) != 1 || top[0].UserID != "2" {
		t.Fatalf("players by wins: %+v", top)
	}

	deps, err := f.s.Deposits(ctx, Range{date(10), date(10)}, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(deps.Deposits) != 1 || deps.Deposits[0].Amount != 5000 || deps.Deposits[0].UserID != "1" || deps.NextAfter != "" {
		t.Fatalf("deposits: %+v", deps)
	}
	// page by page, each entry once
	var seen []string
	after := ""
	for {
		p, err := f.s.Deposits(ctx, Range{date(10), date(11)}, after, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range p.Deposits {
			seen = append(seen, d.LedgerID)
		}
		if p.NextAfter == "" {
			break
		}
		after = p.NextAfter
	}
	all, err := f.s.Deposits(ctx, Range{date(10), date(11)}, "", MaxDeposits)
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) < 2 || len(seen) != len(all.Deposits) || seen[len(seen)-1] != all.Deposits[len(all.Deposits)-1].LedgerID {
		t.Fatalf("pages %v, all %+v", seen, all)
	}
	for _, bad := range []struct {
		after string
		limit int
	}{{"x", 10}, {"", 0}, {"", MaxDeposits + 1}} {
		if _, err := f.s.Deposits(ctx, Range{date(10), date(10)}, bad.after, bad.limit); err == nil {
			t.Fatalf("deposits %+v: no error", bad)
		}
	}
}

func rows(t *testing.T, g *gorm.DB, day time.Time) []entity.ReportPlayerDaily {
	var out []entity.ReportPlayerDaily
	if err := g.Where("day = ?", day).Order("user_id, game_code").Find(&out).Error; err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRebuildIsRepeatableAndClosedDaysStay(t *testing.T) {
	f := newFixture(t)
	f.play()
	f.now = at(10, 23, 0, 0) // the day is not over
	r, err := f.s.Rebuild(context.Background(), date(10), false)
	if err != nil || r.Status != entity.ReportOpen {
		t.Fatalf("%+v %v", r, err)
	}
	first := rows(t, f.g, date(10))
	f.rebuild(10)
	second := rows(t, f.g, date(10))
	if fmt.Sprint(first) != fmt.Sprint(second) || len(first) != 2 {
		t.Fatalf("rebuilt twice:\n%v\n%v", first, second)
	}

	// an hour after the day ended it closes; the worker leaves it then
	f.now = at(11, 1, 0, 0)
	if r, _ := f.s.Rebuild(context.Background(), date(10), false); r.Status != entity.ReportClosed {
		t.Fatalf("not closed: %+v", r)
	}
	f.entry(3, entity.LedgerBet, -1000, "g1", at(10, 20, 0, 0)) // a fix to the data
	f.round(3, "g1", at(10, 20, 0, 0))
	f.s.Run(context.Background())
	if r, _ := f.s.Rebuild(context.Background(), date(10), false); !r.Skipped || r.Bets != 250 {
		t.Fatalf("a closed day changed: %+v", r)
	}
	got, err := f.s.RebuildRange(context.Background(), Range{date(10), date(10)})
	if err != nil || len(got) != 1 || got[0].Bets != 1250 || got[0].Status != entity.ReportClosed || got[0].Players != 3 {
		t.Fatalf("rebuild of a closed day: %+v %v", got, err)
	}
	if _, err := f.s.RebuildRange(context.Background(), Range{date(10), date(12)}); err == nil {
		t.Fatal("a day after today was rebuilt")
	}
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
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(due) != fmt.Sprint([]time.Time{date(5), date(6), date(7), date(8), date(9)}) {
		t.Fatalf("due: %v", due)
	}
	f.s.Run(context.Background())
	var list []entity.ReportDay
	f.g.Order("day").Find(&list)
	status := ""
	for _, d := range list {
		status += d.Day.Format("02") + ":" + d.Status + " "
	}
	if status != "05:closed 06:closed 07:closed 08:closed 09:open " {
		t.Fatalf("days: %s", status)
	}
	sum, _ := f.s.Summary(context.Background(), Range{date(5), date(7)}, GroupDay)
	if sum[0].Deposits != 300 || sum[2].Bets != 300 || sum[2].Players != 1 {
		t.Fatalf("summary: %+v", sum)
	}
}

// The first run starts at the day of the first ledger entry, or today.
func TestFirstRun(t *testing.T) {
	f := newFixture(t)
	f.now = at(9, 10, 0, 0)
	due, _ := f.s.Due(context.Background())
	if fmt.Sprint(due) != fmt.Sprint([]time.Time{date(9)}) {
		t.Fatalf("an empty ledger: %v", due)
	}
	f.entry(1, entity.LedgerDeposit, 100, "", at(7, 0, 10, 0))
	due, _ = f.s.Due(context.Background())
	if fmt.Sprint(due) != fmt.Sprint([]time.Time{date(7), date(8), date(9)}) {
		t.Fatalf("from the first entry: %v", due)
	}
}

func TestParseRange(t *testing.T) {
	for _, c := range []struct {
		from, to, group string
		ok              bool
	}{
		{"2026-01-01", "2027-02-04", GroupDay, true},
		{"2026-01-01", "2027-02-05", GroupDay, false}, // 401 days
		{"2024-01-01", "2026-12-31", GroupMonth, true},
		{"2024-01-01", "2027-01-01", GroupMonth, false},
		{"2017-01-01", "2026-12-31", GroupYear, true},
		{"2016-12-31", "2026-01-01", GroupYear, false},
		{"2026-12-02", "2026-12-01", GroupDay, false},
		{"2026-12-1", "2026-12-01", GroupDay, false},
	} {
		if _, err := ParseRange(c.from, c.to, c.group); (err == nil) != c.ok {
			t.Errorf("%s..%s by %s: %v", c.from, c.to, c.group, err)
		}
	}
}
