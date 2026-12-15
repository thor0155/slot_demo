package monitor

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
	require.NoError(t, c.FlushAll(context.Background()).Err())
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
		ok, err := s.Record(ctx, r)
		require.NoError(t, err)
		assert.True(t, ok, "round %s is counted", r.RoundID)
	}
	ok, err := s.Record(ctx, rounds[1])
	require.NoError(t, err)
	assert.False(t, ok, "a redelivered round is not counted again")
	ok, err = s.Record(ctx, &Round{GameCode: "h", RoundID: "1", UserID: "9", Bet: 50, ClosedAt: now.UnixMilli()})
	require.NoError(t, err)
	assert.True(t, ok, "the same round ID of another game is another round")

	d, err := s.Figures(ctx, now)
	require.NoError(t, err)
	assert.Equal(t, Today{Date: now.In(s.loc).Format(time.DateOnly), Bet: 250, Win: 6040, GGR: -5790, Rounds: 4, Players: 3,
		RTP: 6040.0 / 250}, d.Today)
	require.Len(t, d.Minutes, Minutes)
	last := d.Minutes[Minutes-1]
	assert.EqualValues(t, 250, last.Bet, "this minute")
	assert.EqualValues(t, 6040, last.Win, "this minute")
	assert.EqualValues(t, 4, last.Rounds, "this minute")
	assert.Equal(t, now.Truncate(time.Minute).UnixMilli(), last.At, "this minute")
	assert.EqualValues(t, 0, d.Minutes[0].Rounds, "the first minute")
	assert.Equal(t, now.Truncate(time.Minute).Add(-59*time.Minute).UnixMilli(), d.Minutes[0].At, "the first minute")

	f, err := s.Feed(ctx)
	require.NoError(t, err)
	require.Len(t, f.Rounds, 4)
	assert.Equal(t, "h", f.Rounds[0].GameCode, "newest first")
	require.Len(t, f.BigWins, 1)
	assert.Equal(t, "2", f.BigWins[0].RoundID)
}

// A day is the report timezone's: a round just before midnight there is
// yesterday's, whatever the UTC date.
func TestStatsDayIsTheReportTimezones(t *testing.T) {
	ctx := context.Background()
	s := newStats(t)
	midnight := time.Date(2026, 12, 14, 0, 0, 0, 0, s.loc) // 2026-12-13 16:00 UTC
	for i, at := range []time.Time{midnight.Add(-time.Second), midnight} {
		r := &Round{GameCode: "g", RoundID: string(rune('a' + i)), UserID: "1", Bet: 10, ClosedAt: at.UnixMilli()}
		_, err := s.Record(ctx, r)
		require.NoError(t, err)
	}
	d, err := s.Figures(ctx, midnight.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, "2026-12-14", d.Today.Date)
	assert.EqualValues(t, 1, d.Today.Rounds, "today")
	d, err = s.Figures(ctx, midnight.Add(-time.Minute))
	require.NoError(t, err)
	assert.Equal(t, "2026-12-13", d.Today.Date)
	assert.EqualValues(t, 1, d.Today.Rounds, "yesterday")
}

func TestBig(t *testing.T) {
	s := &Stats{bigWin: 50}
	for _, c := range []struct {
		bet, win int64
		big      bool
	}{{100, 5000, true}, {100, 4999, false}, {0, 1000, false}} {
		assert.Equal(t, c.big, s.Big(c.bet, c.win), "Big(%d, %d)", c.bet, c.win)
	}
}
