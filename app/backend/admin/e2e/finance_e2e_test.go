//go:build e2e

package e2e

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
	paymentv1 "slotdemo/pkg/pb/slotdemo/payment/v1"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/stretchr/testify/require"
)

// reportToday is today's report day (REPORT_TIMEZONE of the stack).
func reportToday(t *testing.T) string {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Taipei")
	require.NoError(t, err)
	return time.Now().In(loc).Format(time.DateOnly)
}

// Only super admins and finance see the reports and reconciliation; finance
// gives bonuses within the limit but no corrections.
func TestFinanceRoles(t *testing.T) {
	day := reportToday(t)
	viewer, operator, fin := signedIn(t, "viewer"), signedIn(t, "operator"), signedIn(t, "finance")
	reads := []string{
		"/reports/revenue?from=" + day + "&to=" + day,
		"/reports/games?from=" + day + "&to=" + day,
		"/reports/players?from=" + day + "&to=" + day,
		"/reports/payments?from=" + day + "&to=" + day,
		"/reports/revenue?format=csv&from=" + day + "&to=" + day,
		"/reconciliations",
		"/reconciliations/1",
		"/reconciliations/1/items",
	}
	for _, a := range []*Admin{viewer, operator} {
		for _, p := range reads {
			resp := call(t, "GET", p, nil, a)
			require.Equal(t, 403, resp.Status, "%s", resp.Raw)
			require.Equal(t, "Forbidden", resp.Error.Code)
		}
		resp := call(t, "POST", "/reconciliations", map[string]any{"day": day, "kind": "provider"}, a)
		require.Equal(t, 403, resp.Status, "%s", resp.Raw)
		require.Equal(t, "Forbidden", resp.Error.Code)
		resp = call(t, "POST", "/reconciliations/items/1/resolve", map[string]any{"note": "x"}, a)
		require.Equal(t, 403, resp.Status, "%s", resp.Raw)
		require.Equal(t, "Forbidden", resp.Error.Code)
	}
	for _, p := range reads[:6] {
		r := call(t, "GET", p, nil, fin)
		require.Equal(t, 200, r.Status, "finance %s: %s", p, r.Raw)
	}

	r := call(t, "GET", "/me", nil, fin)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.EqualValues(t, float64(100000), r.Map(t)["adjust_limit"], "finance adjust_limit: %s", r.Raw)
	p := e2ekit.NewPlayer(t, "adm-fin")
	key := "e2e-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	resp := adjust(t, fin, p.ID, 1*credit, key+"-c")
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "BonusOnly", resp.Error.Code)
	resp = bonus(t, fin, p.ID, 100000*credit+1, key+"-big")
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "AdjustLimitExceeded", resp.Error.Code)
	r = bonus(t, fin, p.ID, 10*credit, key+"-b")
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var e ledgerEntry
	r.Into(t, &e)
	require.Equal(t, "bonus", e.Type, "finance bonus")
	require.EqualValues(t, 10*credit, e.Amount, "finance bonus")
	require.Equal(t, "admin:"+fin.ID, e.Operator, "finance bonus")
}

type revenueRow struct {
	Period  string `json:"period"`
	Bets    int64  `json:"bets"`
	Bonuses int64  `json:"bonuses"`
	Closed  bool   `json:"closed"`
}

type playerRow struct {
	Rank   int    `json:"rank"`
	UserID string `json:"user_id"`
	Email  string `json:"email"`
	Bets   int64  `json:"bets"`
}

type paymentRow struct {
	Period     string `json:"period"`
	PackCode   string `json:"pack_code"`
	Paid       int64  `json:"paid"`
	PaidAmount int64  `json:"paid_amount"`
}

// rebuildToday rebuilds today's reports of platform and payment, so the
// reports show it now.
func rebuildToday(t *testing.T, day string) {
	t.Helper()
	_, err := platformv1.NewReportServiceClient(e2ekit.Platform(t)).RebuildReport(context.Background(),
		&platformv1.RebuildReportRequest{From: day, To: day})
	require.NoError(t, err)
	_, err = paymentv1.NewReportServiceClient(e2ekit.Payment(t)).RebuildReport(context.Background(),
		&paymentv1.RebuildReportRequest{From: day, To: day})
	require.NoError(t, err)
}

// The reports are platform's and payment's figures, each also as CSV; an
// export is in the audit log.
func TestFinanceReports(t *testing.T) {
	day := reportToday(t)
	fin := signedIn(t, "finance")
	p := e2ekit.NewPlayer(t, "adm-rep")
	resp := bonus(t, superAdmin(t), p.ID, 5*credit, "e2e-rep-"+strconv.FormatInt(time.Now().UnixNano(), 36))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	rebuildToday(t, day)

	r := call(t, "GET", "/reports/revenue?from="+day+"&to="+day, nil, fin)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var rev []revenueRow
	r.Into(t, &rev)
	require.Len(t, rev, 1, "revenue: %s", r.Raw)
	require.EqualValues(t, day, rev[0].Period, "revenue: %s", r.Raw)
	require.True(t, rev[0].Bonuses >= 5*credit, "revenue: %s", r.Raw)
	require.False(t, rev[0].Closed, "revenue: %s", r.Raw)
	month := day[:7]
	r = call(t, "GET", "/reports/revenue?group=month&from="+month+"-01&to="+day, nil, fin)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	r.Into(t, &rev)
	require.Len(t, rev, 1, "revenue by month: %s", r.Raw)
	require.EqualValues(t, month, rev[0].Period, "revenue by month: %s", r.Raw)
	resp = call(t, "GET", "/reports/revenue?from="+day+"&to=2000-01-01", nil, fin)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = call(t, "GET", "/reports/revenue?from="+day, nil, fin)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = call(t, "GET", "/reports/players?sort=luck&from="+day+"&to="+day, nil, fin)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)

	r = call(t, "GET", "/reports/games?from="+day+"&to="+day, nil, fin)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	// by year, the games of five years (over 400 days) go with the summary
	year, _ := strconv.Atoi(day[:4])
	years := "from=" + strconv.Itoa(year-4) + "-01-01&to=" + strconv.Itoa(year) + "-12-31"
	r = call(t, "GET", "/reports/revenue?group=year&"+years, nil, fin)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	r.Into(t, &rev)
	require.Len(t, rev, 5, "revenue by year: %s", r.Raw)
	require.EqualValues(t, day[:4], rev[4].Period, "revenue by year: %s", r.Raw)
	resp = call(t, "GET", "/reports/games?group=year&"+years, nil, fin)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = call(t, "GET", "/reports/games?"+years, nil, fin)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	games := download(t, fin, "/reports/games?format=csv&group=year&"+years).Body
	require.True(t, strings.HasPrefix(games, "\xEF\xBB\xBFgame_code,"), "games csv: %q", games)

	r = call(t, "GET", "/reports/players?sort=bets&limit=100&from="+day+"&to="+day, nil, fin)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var players []playerRow
	r.Into(t, &players)
	for i, pl := range players {
		require.Equal(t, i+1, pl.Rank, "players: %s", r.Raw)
		if i > 0 {
			require.LessOrEqual(t, pl.Bets, players[i-1].Bets, "players: %s", r.Raw)
		}
	}
	if len(players) > 0 {
		require.NotEmpty(t, players[0].Email, "players without member: %s", r.Raw)
	}

	r = call(t, "GET", "/reports/payments?by=pack&from="+day+"&to="+day, nil, fin)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var pays []paymentRow
	r.Into(t, &pays)
	for _, row := range pays {
		require.EqualValues(t, day, row.Period, "payments by pack: %s", r.Raw)
		require.NotEmpty(t, row.PackCode, "payments by pack: %s", r.Raw)
	}

	before := financeAudit(t, "report.export", "report", "revenue")
	res := download(t, fin, "/reports/revenue?format=csv&group=day&from="+day+"&to="+day)
	require.Equal(t, "text/csv; charset=utf-8", res.Header.Get("Content-Type"), "csv headers")
	require.Equal(t, `attachment; filename="revenue_`+day+`_`+day+`.csv"`, res.Header.Get("Content-Disposition"), "csv headers")
	lines := strings.Split(strings.TrimSpace(res.Body), "\n")
	require.True(t, strings.HasPrefix(lines[0], "\xEF\xBB\xBFperiod,bets,wins,ggr,rtp,bonuses,ngr"), "csv: %q", res.Body)
	require.Len(t, lines, 2, "csv: %q", res.Body)
	require.True(t, strings.HasPrefix(lines[1], day+","), "csv: %q", res.Body)
	require.EqualValues(t, before+1, financeAudit(t, "report.export", "report", "revenue"), "the export is not in the audit log")
	res = download(t, fin, "/reports/payments?format=csv&by=pack&from="+day+"&to="+day)
	require.True(t, strings.HasPrefix(res.Body, "\xEF\xBB\xBFperiod,pack_code,created,paid,paid_amount_twd"), "payments csv: %q", res.Body)
}

func financeAudit(t *testing.T, action, targetType, target string) int64 {
	t.Helper()
	r := call(t, "GET", "/audit-logs?action="+action+"&target_type="+targetType+"&target_id="+target, nil, superAdmin(t))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	return total(t, r)
}

type csvFile struct {
	Header http.Header
	Body   string
}

// download reads a file answer, headers and body.
func download(t *testing.T, a *Admin, path string) csvFile {
	t.Helper()
	req, err := http.NewRequest("GET", adminURL+path, nil)
	require.NoError(t, err)
	for k, v := range a.auth() {
		req.Header.Set(k, v)
	}
	res, err := e2ekit.HTTP.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	require.Equal(t, 200, res.StatusCode, "%s: %s", path, b)
	return csvFile{Header: res.Header, Body: string(b)}
}

type adminRun struct {
	ID        string `json:"id"`
	Day       string `json:"day"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	StartedBy string `json:"started_by"`
}

type adminItem struct {
	ID         string `json:"id"`
	Issue      string `json:"issue"`
	OrderID    string `json:"order_id"`
	Status     string `json:"status"`
	Note       string `json:"note"`
	ResolvedBy string `json:"resolved_by"`
}

// A pay-wrong charge shows as an issue of a provider run started from
// admin; finance resolves it with a note, once.
func TestFinanceReconciliation(t *testing.T) {
	day := reportToday(t)
	fin := signedIn(t, "finance")
	p := e2ekit.NewPlayer(t, "adm-rec")
	r := e2ekit.Call(t, "POST", paymentURL+"/api/payment/v1/orders", map[string]any{"pack": "pack_100"}, e2ekit.Bearer(p.Access))
	require.Equal(t, 201, r.Status, "%s", r.Raw)
	var o struct {
		ID     string `json:"id"`
		PayURL string `json:"pay_url"`
	}
	r.Into(t, &o)
	u, _ := url.Parse(o.PayURL)
	noRedirect := &http.Client{Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noRedirect.PostForm(strings.Split(o.PayURL, "?")[0], url.Values{"t": {u.Query().Get("t")}, "action": {"pay_wrong"}})
	require.NoError(t, err)
	res.Body.Close()
	require.EqualValues(t, http.StatusSeeOther, res.StatusCode, "pay_wrong")

	resp := call(t, "POST", "/reconciliations", map[string]any{"day": day, "kind": "cash"}, fin)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = call(t, "POST", "/reconciliations", map[string]any{"day": "14-12-2026", "kind": "provider"}, fin)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	r = call(t, "POST", "/reconciliations", map[string]any{"day": day, "kind": "provider"}, fin)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var run adminRun
	r.Into(t, &run)
	require.EqualValues(t, day, run.Day, "run: %s", r.Raw)
	require.Equal(t, "provider", run.Kind, "run: %s", r.Raw)
	require.Equal(t, "admin:"+fin.ID, run.StartedBy, "run: %s", r.Raw)
	require.EqualValues(t, 1, financeAudit(t, "recon.start", "recon_run", run.ID), "the run is not in the audit log")
	deadline := time.Now().Add(30 * time.Second)
	for run.Status == "running" {
		require.False(t, time.Now().After(deadline), "run %s still running", run.ID)
		time.Sleep(200 * time.Millisecond)
		r = call(t, "GET", "/reconciliations/"+run.ID, nil, fin)
		require.Equal(t, 200, r.Status, "%s", r.Raw)
		r.Into(t, &run)
	}
	require.Equal(t, "done", run.Status, "run: %s", r.Raw)
	r = call(t, "GET", "/reconciliations?kind=provider&from="+day+"&to="+day, nil, fin)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.True(t, total(t, r) >= 1, "runs: %s", r.Raw)

	r = call(t, "GET", "/reconciliations/"+run.ID+"/items?status=open", nil, fin)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var list []adminItem
	r.Into(t, &list)
	var it *adminItem
	for i := range list {
		if list[i].OrderID == o.ID && list[i].Issue == "not_paid_here" {
			it = &list[i]
		}
	}
	require.NotNil(t, it, "no issue for order %s: %s", o.ID, r.Raw)
	resp = call(t, "POST", "/reconciliations/items/"+it.ID+"/resolve", map[string]any{"note": "  "}, fin)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	r = call(t, "POST", "/reconciliations/items/"+it.ID+"/resolve", map[string]any{"note": "e2e refunded"}, fin)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var done adminItem
	r.Into(t, &done)
	require.Equal(t, "resolved", done.Status, "resolved: %s", r.Raw)
	require.Equal(t, "e2e refunded", done.Note, "resolved: %s", r.Raw)
	require.Equal(t, "admin:"+fin.ID, done.ResolvedBy, "resolved: %s", r.Raw)
	resp = call(t, "POST", "/reconciliations/items/"+it.ID+"/resolve", map[string]any{"note": "again"}, fin)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	require.EqualValues(t, 1, financeAudit(t, "recon.resolve", "recon_item", it.ID), "the resolve is not in the audit log once")
	resp = call(t, "GET", "/reconciliations/999999999", nil, fin)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
}
