//go:build e2e

package e2e

import (
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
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
	if err != nil {
		t.Fatal(err)
	}
	return time.Now().In(loc).Format(time.DateOnly)
}

// The reports, rebuilt on demand, add up what the ledger holds: a stage's
// own game is played by no one else, so its row is exact.
func TestReports(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, roundID(), 10*credit, 25*credit)), 200, "")
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, roundID(), 9000*credit, 0)), 200, "")

	day := reportToday(t)
	base := e2ekit.PlatformURL + "/internal/v1/reports"
	r := internalCall(t, "POST", "/reports/rebuild", map[string]any{"from": day, "to": day})
	e2ekit.Expect(t, r, 200, "")
	var rebuilt []struct {
		Day    string `json:"day"`
		Status string `json:"status"`
	}
	r.Into(t, &rebuilt)
	if len(rebuilt) != 1 || rebuilt[0].Day != day || rebuilt[0].Status != "open" {
		t.Fatalf("rebuild: %s", r.Raw)
	}

	h := e2ekit.Internal(t)
	r = e2ekit.Call(t, "GET", base+"/games?from="+day+"&to="+day, nil, h)
	e2ekit.Expect(t, r, 200, "")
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
	if g == nil || g.reportFigures != want || g.Provider != s.prov.Code {
		t.Fatalf("game row of %s: %s", s.game, r.Raw)
	}

	r = e2ekit.Call(t, "GET", base+"/summary?from="+day+"&to="+day, nil, h)
	e2ekit.Expect(t, r, 200, "")
	var sum []reportPeriod
	r.Into(t, &sum)
	if len(sum) != 1 || sum[0].Period != day || sum[0].Closed || sum[0].Bets < want.Bets ||
		sum[0].Rounds < want.Rounds || sum[0].Bonuses < signupBonus || sum[0].NGR != sum[0].GGR-sum[0].Bonuses {
		t.Fatalf("summary: %s", r.Raw)
	}

	r = e2ekit.Call(t, "GET", base+"/players?from="+day+"&to="+day+"&sort=ggr&limit=100", nil, h)
	e2ekit.Expect(t, r, 200, "")
	var players []reportPlayer
	r.Into(t, &players)
	found := false
	for i, pl := range players {
		if i > 0 && pl.GGR > players[i-1].GGR {
			t.Fatalf("players not by ggr: %s", r.Raw)
		}
		if pl.UserID == p.ID {
			found = pl.Bets == want.Bets && pl.Wins == want.Wins && pl.GGR == want.GGR && pl.Rounds == 2
		}
	}
	if !found {
		t.Fatalf("player %s: %s", p.ID, r.Raw)
	}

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
		e2ekit.Expect(t, e2ekit.Call(t, "GET", base+bad, nil, h), 400, "InvalidRequest")
	}
	// the games of a summary by month or year: the range is limited as the
	// summary's
	for _, good := range []string{"/games?from=2024-01-01&to=2026-12-31&group=month",
		"/games?from=2022-01-01&to=2026-12-31&group=year"} {
		e2ekit.Expect(t, e2ekit.Call(t, "GET", base+good, nil, h), 200, "")
	}
	r = e2ekit.Call(t, "GET", base+"/deposits?from="+day+"&to="+day+"&limit=1", nil, h)
	e2ekit.Expect(t, r, 200, "")
	var deps struct {
		Deposits  []map[string]any `json:"deposits"`
		NextAfter string           `json:"next_after"`
	}
	r.Into(t, &deps)
	if len(deps.Deposits) > 1 || (deps.NextAfter != "" && deps.NextAfter != deps.Deposits[0]["ledger_id"]) {
		t.Fatalf("deposits: %s", r.Raw)
	}
	e2ekit.Expect(t, internalCall(t, "POST", "/reports/rebuild",
		map[string]any{"from": day, "to": "2999-01-01"}), 400, "InvalidRequest")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", base+"/summary?from="+day+"&to="+day, nil, nil), 403, "Forbidden")
}
