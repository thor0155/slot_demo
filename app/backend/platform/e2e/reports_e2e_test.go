//go:build e2e

package e2e

import (
	"strconv"
	"testing"
	"time"

	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/errorx"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
)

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
	rc := reports(t)
	rebuilt, err := rc.RebuildReport(ctx, &platformv1.RebuildReportRequest{From: day, To: day})
	require.NoError(t, err)
	require.Len(t, rebuilt.GetDays(), 1, "rebuild: %v", rebuilt)
	require.Equal(t, day, rebuilt.GetDays()[0].GetDay(), "rebuild: %v", rebuilt)
	require.Equal(t, "open", rebuilt.GetDays()[0].GetStatus(), "rebuild: %v", rebuilt)

	gs, err := rc.GetGameFigures(ctx, &platformv1.GetGameFiguresRequest{From: day, To: day})
	require.NoError(t, err)
	var g *platformv1.GameFigures
	for _, x := range gs.GetGames() {
		if x.GetGameCode() == s.game {
			g = x
		}
	}
	want := &platformv1.Figures{Bets: 9010 * credit, Wins: 25 * credit, Ggr: 8985 * credit,
		Rtp: 25.0 / 9010, Rounds: 2, Players: 1}
	require.NotNil(t, g, "game row of %s: %v", s.game, gs)
	require.True(t, proto.Equal(want, g.GetFigures()), "game row: %v", g)
	require.Equal(t, s.prov.Code, g.GetProvider(), "game row: %v", g)

	sum, err := rc.GetSummary(ctx, &platformv1.GetSummaryRequest{From: day, To: day})
	require.NoError(t, err)
	require.Len(t, sum.GetPeriods(), 1, "summary: %v", sum)
	period := sum.GetPeriods()[0]
	require.Equal(t, day, period.GetPeriod(), "summary: %v", sum)
	require.False(t, period.GetClosed(), "summary: %v", sum)
	require.GreaterOrEqual(t, period.GetFigures().GetBets(), want.GetBets(), "summary: %v", sum)
	require.GreaterOrEqual(t, period.GetFigures().GetRounds(), want.GetRounds(), "summary: %v", sum)
	require.GreaterOrEqual(t, period.GetBonuses(), int64(signupBonus), "summary: %v", sum)
	require.Equal(t, period.GetFigures().GetGgr()-period.GetBonuses(), period.GetNgr(), "summary: %v", sum)

	top, err := rc.GetTopPlayers(ctx, &platformv1.GetTopPlayersRequest{From: day, To: day,
		Sort: platformv1.PlayerSort_PLAYER_SORT_GGR, Limit: 100})
	require.NoError(t, err)
	found := false
	for i, pl := range top.GetPlayers() {
		if i > 0 {
			require.LessOrEqual(t, pl.GetGgr(), top.GetPlayers()[i-1].GetGgr(), "players not by ggr: %v", top)
		}
		if strconv.FormatUint(pl.GetUserId(), 10) == p.ID {
			found = pl.GetBets() == want.GetBets() && pl.GetWins() == want.GetWins() && pl.GetGgr() == want.GetGgr() && pl.GetRounds() == 2
		}
	}
	require.True(t, found, "player %s: %v", p.ID, top)

	month, year := platformv1.ReportGroup_REPORT_GROUP_MONTH, platformv1.ReportGroup_REPORT_GROUP_YEAR
	for name, call := range map[string]func() error{
		"no to": func() error { _, err := rc.GetSummary(ctx, &platformv1.GetSummaryRequest{From: day}); return err },
		"bad from": func() error {
			_, err := rc.GetSummary(ctx, &platformv1.GetSummaryRequest{From: "2026-13-01", To: day})
			return err
		},
		"reversed": func() error {
			_, err := rc.GetSummary(ctx, &platformv1.GetSummaryRequest{From: day, To: "2020-01-01"})
			return err
		},
		"unknown group": func() error {
			_, err := rc.GetSummary(ctx, &platformv1.GetSummaryRequest{From: day, To: day, Group: 9})
			return err
		},
		"days too long": func() error {
			_, err := rc.GetGameFigures(ctx, &platformv1.GetGameFiguresRequest{From: "2020-01-01", To: "2026-12-31"})
			return err
		},
		"months too long": func() error {
			_, err := rc.GetGameFigures(ctx, &platformv1.GetGameFiguresRequest{From: "2020-01-01", To: "2026-12-31", Group: month})
			return err
		},
		"years too long": func() error {
			_, err := rc.GetGameFigures(ctx, &platformv1.GetGameFiguresRequest{From: "2016-01-01", To: "2026-12-31", Group: year})
			return err
		},
		"unknown sort": func() error {
			_, err := rc.GetTopPlayers(ctx, &platformv1.GetTopPlayersRequest{From: day, To: day, Sort: 9})
			return err
		},
		"too many players": func() error {
			_, err := rc.GetTopPlayers(ctx, &platformv1.GetTopPlayersRequest{From: day, To: day, Limit: 101})
			return err
		},
		"too many deposits": func() error {
			_, err := rc.ListDeposits(ctx, &platformv1.ListDepositsRequest{From: day, To: day, Limit: 1001})
			return err
		},
		"rebuild the future": func() error {
			_, err := rc.RebuildReport(ctx, &platformv1.RebuildReportRequest{From: day, To: "2999-01-01"})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) { requireRefused(t, call(), codes.InvalidArgument, errorx.ErrorCodeInvalidRequest) })
	}
	// the games of a summary by month or year: the range is limited as the
	// summary's
	_, err = rc.GetGameFigures(ctx, &platformv1.GetGameFiguresRequest{From: "2024-01-01", To: "2026-12-31", Group: month})
	require.NoError(t, err)
	_, err = rc.GetGameFigures(ctx, &platformv1.GetGameFiguresRequest{From: "2022-01-01", To: "2026-12-31", Group: year})
	require.NoError(t, err)

	deps, err := rc.ListDeposits(ctx, &platformv1.ListDepositsRequest{From: day, To: day, Limit: 1})
	require.NoError(t, err)
	require.LessOrEqual(t, len(deps.GetDeposits()), 1, "deposits: %v", deps)
	if deps.GetNextAfter() != 0 {
		require.Equal(t, deps.GetDeposits()[0].GetLedgerId(), deps.GetNextAfter(), "deposits: %v", deps)
	}
}
