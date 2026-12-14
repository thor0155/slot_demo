package monitor

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/thor0155/go-framework/testenv"
)

var redisEnv testenv.Redis

func TestMain(m *testing.M) {
	code := m.Run()
	redisEnv.Stop()
	os.Exit(code)
}

func newStats(t *testing.T) *Stats {
	c := redisEnv.Client(t)
	if err := c.FlushAll(context.Background()).Err(); err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Taipei")
	return NewStats(func() redis.UniversalClient { return c }, loc, 50)
}

func TestStatsCountsEachRoundOnce(t *testing.T) {
	ctx := context.Background()
	s := newStats(t)
	now := time.Now()
	rounds := []*Round{
		{GameCode: "g", RoundID: "1", UserID: "7", Bet: 100, Win: 0, ClosedAt: now.UnixMilli()},
		{GameCode: "g", RoundID: "2", UserID: "7", Bet: 100, Win: 6000, Big: true, ClosedAt: now.UnixMilli()},
		{GameCode: "g", RoundID: "3", UserID: "8", Bet: 0, Win: 40, ClosedAt: now.UnixMilli()},
	}
	for _, r := range rounds {
		if ok, err := s.Record(ctx, r); err != nil || !ok {
			t.Fatalf("record %s: %v %v", r.RoundID, ok, err)
		}
	}
	// redelivered: not counted again
	if ok, err := s.Record(ctx, rounds[1]); err != nil || ok {
		t.Fatalf("a round recorded twice: %v %v", ok, err)
	}
	// the same round ID of another game is another round
	if ok, _ := s.Record(ctx, &Round{GameCode: "h", RoundID: "1", UserID: "9", Bet: 50, ClosedAt: now.UnixMilli()}); !ok {
		t.Fatal("another game's round not counted")
	}

	d, err := s.Figures(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	want := Today{Date: now.In(s.loc).Format(time.DateOnly), Bet: 250, Win: 6040, GGR: -5790, Rounds: 4, Players: 3,
		RTP: 6040.0 / 250}
	if d.Today != want {
		t.Fatalf("today: got %+v, want %+v", d.Today, want)
	}
	if len(d.Minutes) != Minutes {
		t.Fatalf("minutes: %d", len(d.Minutes))
	}
	last := d.Minutes[Minutes-1]
	if last.Bet != 250 || last.Win != 6040 || last.Rounds != 4 || last.At != now.Truncate(time.Minute).UnixMilli() {
		t.Fatalf("this minute: %+v", last)
	}
	if d.Minutes[0].Rounds != 0 || d.Minutes[0].At != now.Truncate(time.Minute).Add(-59*time.Minute).UnixMilli() {
		t.Fatalf("first minute: %+v", d.Minutes[0])
	}

	f, err := s.Feed(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Rounds) != 4 || f.Rounds[0].GameCode != "h" || len(f.BigWins) != 1 || f.BigWins[0].RoundID != "2" {
		t.Fatalf("feed: %+v", f)
	}
}

// A day is the report timezone's: a round just before midnight there is
// yesterday's, whatever the UTC date.
func TestStatsDayIsTheReportTimezones(t *testing.T) {
	ctx := context.Background()
	s := newStats(t)
	midnight := time.Date(2026, 12, 14, 0, 0, 0, 0, s.loc) // 2026-12-13 16:00 UTC
	for i, at := range []time.Time{midnight.Add(-time.Second), midnight} {
		r := &Round{GameCode: "g", RoundID: string(rune('a' + i)), UserID: "1", Bet: 10, ClosedAt: at.UnixMilli()}
		if _, err := s.Record(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	d, err := s.Figures(ctx, midnight.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if d.Today.Date != "2026-12-14" || d.Today.Rounds != 1 {
		t.Fatalf("today: %+v", d.Today)
	}
	d, _ = s.Figures(ctx, midnight.Add(-time.Minute))
	if d.Today.Date != "2026-12-13" || d.Today.Rounds != 1 {
		t.Fatalf("yesterday: %+v", d.Today)
	}
}

func TestBig(t *testing.T) {
	s := &Stats{bigWin: 50}
	for _, c := range []struct {
		bet, win int64
		big      bool
	}{{100, 5000, true}, {100, 4999, false}, {0, 1000, false}} {
		if s.Big(c.bet, c.win) != c.big {
			t.Errorf("Big(%d, %d) = %v", c.bet, c.win, !c.big)
		}
	}
}
