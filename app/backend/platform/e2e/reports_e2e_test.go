//go:build e2e

package e2e

import (
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

	"github.com/stretchr/testify/require"
)

type reportFigures struct {
	Bets    int64   `json:"bets"`
	Wins    int64   `json:"wins"`
	GGR     int64   `json:"ggr"`
	RTP     float64 `json:"rtp"`
	Rounds  int64   `json:"rounds"`
	Players int64   `json:"players"`
}

type reportPeriod struct {
	Period string `json:"period"`
	reportFigures
	Bonuses     int64 `json:"bonuses"`
	NGR         int64 `json:"ngr"`
	Adjustments int64 `json:"adjustments"`
	Closed      bool  `json:"closed"`
}

type reportGame struct {
	GameCode string `json:"game_code"`
	Provider string `json:"provider"`
	reportFigures
}

type reportPlayer struct {
	UserID string `json:"user_id"`
	Bets   int64  `json:"bets"`
	Wins   int64  `json:"wins"`
	GGR    int64  `json:"ggr"`
	Rounds int64  `json:"rounds"`
}

// reportToday is today's report day (REPORT_TIMEZONE of the stack).
func reportToday(t *testing.T) string {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Taipei")
	require.NoError(t, err)
	return time.Now().In(loc).Format(time.DateOnly)
}

// The reports, rebuilt on demand, add up what the ledger holds: a stage's
// own game is played by no one else, so its row is exact.
func TestReports(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	resp := s.settle(t, s.settleBody(p, roundID(), 10*credit, 25*credit))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = s.settle(t, s.settleBody(p, roundID(), 9000*credit, 0))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)

	day := reportToday(t)
	base := e2ekit.PlatformURL + "/internal/v1/reports"
	r := internalCall(t, "POST", "/reports/rebuild", map[string]any{"from": day, "to": day})
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var rebuilt []struct {
		Day    string `json:"day"`
		Status string `json:"status"`
	}
	r.Into(t, &rebuilt)
	require.Len(t, rebuilt, 1, "rebuild: %s", r.Raw)
	require.EqualValues(t, day, rebuilt[0].Day, "rebuild: %s", r.Raw)
	require.Equal(t, "open", rebuilt[0].Status, "rebuild: %s", r.Raw)

	h := e2ekit.Internal(t)
	r = e2ekit.Call(t, "GET", base+"/games?from="+day+"&to="+day, nil, h)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var games []reportGame
	r.Into(t, &games)
	var g *reportGame
	for i := range games {
		if games[i].GameCode == s.game {
			g = &games[i]
		}
	}
	want := reportFigures{Bets: 9010 * credit, Wins: 25 * credit, GGR: 8985 * credit,
		RTP: 25.0 / 9010, Rounds: 2, Players: 1}
	require.NotNil(t, g, "game row of %s: %s", s.game, r.Raw)
	require.EqualValues(t, want, g.reportFigures, "game row of: %s", r.Raw)
	require.EqualValues(t, s.prov.Code, g.Provider, "game row of: %s", r.Raw)

	r = e2ekit.Call(t, "GET", base+"/summary?from="+day+"&to="+day, nil, h)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var sum []reportPeriod
	r.Into(t, &sum)
	require.Len(t, sum, 1, "summary: %s", r.Raw)
	require.EqualValues(t, day, sum[0].Period, "summary: %s", r.Raw)
	require.False(t, sum[0].Closed, "summary: %s", r.Raw)
	require.True(t, sum[0].Bets >= want.Bets, "summary: %s", r.Raw)
	require.True(t, sum[0].Rounds >= want.Rounds, "summary: %s", r.Raw)
	require.True(t, sum[0].Bonuses >= signupBonus, "summary: %s", r.Raw)
	require.EqualValues(t, sum[0].GGR-sum[0].Bonuses, sum[0].NGR, "summary: %s", r.Raw)

	r = e2ekit.Call(t, "GET", base+"/players?from="+day+"&to="+day+"&sort=ggr&limit=100", nil, h)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var players []reportPlayer
	r.Into(t, &players)
	found := false
	for i, pl := range players {
		if i > 0 {
			require.LessOrEqual(t, pl.GGR, players[i-1].GGR, "players not by ggr: %s", r.Raw)
		}
		if pl.UserID == p.ID {
			found = pl.Bets == want.Bets && pl.Wins == want.Wins && pl.GGR == want.GGR && pl.Rounds == 2
		}
	}
	require.True(t, found, "player %s: %s", p.ID, r.Raw)

	for _, bad := range []string{
		"/summary?from=" + day,
		"/summary?from=2026-13-01&to=" + day,
		"/summary?from=" + day + "&to=2020-01-01",
		"/summary?from=2020-01-01&to=2026-12-31&group=week",
		"/games?from=2020-01-01&to=2026-12-31",
		"/games?from=2020-01-01&to=2026-12-31&group=month",
		"/games?from=2016-01-01&to=2026-12-31&group=year",
		"/players?from=" + day + "&to=" + day + "&sort=rtp",
		"/players?from=" + day + "&to=" + day + "&limit=101",
		"/deposits?from=" + day + "&to=" + day + "&limit=1001",
		"/deposits?from=" + day + "&to=" + day + "&after=x",
	} {
		resp := e2ekit.Call(t, "GET", base+bad, nil, h)
		require.Equal(t, 400, resp.Status, "%s", resp.Raw)
		require.Equal(t, "InvalidRequest", resp.Error.Code)
	}
	// the games of a summary by month or year: the range is limited as the
	// summary's
	for _, good := range []string{"/games?from=2024-01-01&to=2026-12-31&group=month",
		"/games?from=2022-01-01&to=2026-12-31&group=year"} {
		resp := e2ekit.Call(t, "GET", base+good, nil, h)
		require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	}
	r = e2ekit.Call(t, "GET", base+"/deposits?from="+day+"&to="+day+"&limit=1", nil, h)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var deps struct {
		Deposits  []map[string]any `json:"deposits"`
		NextAfter string           `json:"next_after"`
	}
	r.Into(t, &deps)
	require.LessOrEqual(t, len(deps.Deposits), 1, "deposits: %s", r.Raw)
	if deps.NextAfter != "" {
		require.Equal(t, deps.Deposits[0]["ledger_id"], deps.NextAfter, "deposits: %s", r.Raw)
	}
	resp = internalCall(t, "POST", "/reports/rebuild",
		map[string]any{"from": day, "to": "2999-01-01"})
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = e2ekit.Call(t, "GET", base+"/summary?from="+day+"&to="+day, nil, nil)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
}
