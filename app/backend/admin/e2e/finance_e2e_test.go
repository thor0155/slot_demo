//go:build e2e

package e2e

import (
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
)

// reportToday is today's report day (REPORT_TIMEZONE of the stack).
func reportToday(t *testing.T) string {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Taipei")
	if err != nil {
		t.Fatal(err)
	}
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
			e2ekit.Expect(t, call(t, "GET", p, nil, a), 403, "Forbidden")
		}
		e2ekit.Expect(t, call(t, "POST", "/reconciliations", map[string]any{"day": day, "kind": "provider"}, a), 403, "Forbidden")
		e2ekit.Expect(t, call(t, "POST", "/reconciliations/items/1/resolve", map[string]any{"note": "x"}, a), 403, "Forbidden")
	}
	for _, p := range reads[:6] {
		if r := call(t, "GET", p, nil, fin); r.Status != 200 {
			t.Fatalf("finance %s: %d %s", p, r.Status, r.Raw)
		}
	}

	r := call(t, "GET", "/me", nil, fin)
	e2ekit.Expect(t, r, 200, "")
	if r.Map(t)["adjust_limit"] != float64(100000) {
		t.Fatalf("finance adjust_limit: %s", r.Raw)
	}
	p := e2ekit.NewPlayer(t, "adm-fin")
	key := "e2e-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	e2ekit.Expect(t, adjust(t, fin, p.ID, 1*credit, key+"-c"), 403, "Forbidden")
	e2ekit.Expect(t, bonus(t, fin, p.ID, 100000*credit+1, key+"-big"), 403, "Forbidden")
	r = bonus(t, fin, p.ID, 10*credit, key+"-b")
	e2ekit.Expect(t, r, 200, "")
	var e ledgerEntry
	r.Into(t, &e)
	if e.Type != "bonus" || e.Amount != 10*credit || e.Operator != "admin:"+fin.ID {
		t.Fatalf("finance bonus: %+v", e)
	}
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

func rebuildToday(t *testing.T, base, day string) {
	t.Helper()
	r := e2ekit.Call(t, "POST", base+"/internal/v1/reports/rebuild", map[string]any{"from": day, "to": day}, e2ekit.Internal(t))
	e2ekit.Expect(t, r, 200, "")
}

// The reports are platform's and payment's figures, each also as CSV; an
// export is in the audit log.
func TestFinanceReports(t *testing.T) {
	day := reportToday(t)
	fin := signedIn(t, "finance")
	p := e2ekit.NewPlayer(t, "adm-rep")
	e2ekit.Expect(t, bonus(t, superAdmin(t), p.ID, 5*credit, "e2e-rep-"+strconv.FormatInt(time.Now().UnixNano(), 36)), 200, "")
	rebuildToday(t, e2ekit.PlatformURL, day)
	rebuildToday(t, paymentURL, day)

	r := call(t, "GET", "/reports/revenue?from="+day+"&to="+day, nil, fin)
	e2ekit.Expect(t, r, 200, "")
	var rev []revenueRow
	r.Into(t, &rev)
	if len(rev) != 1 || rev[0].Period != day || rev[0].Bonuses < 5*credit || rev[0].Closed {
		t.Fatalf("revenue: %s", r.Raw)
	}
	month := day[:7]
	r = call(t, "GET", "/reports/revenue?group=month&from="+month+"-01&to="+day, nil, fin)
	e2ekit.Expect(t, r, 200, "")
	r.Into(t, &rev)
	if len(rev) != 1 || rev[0].Period != month {
		t.Fatalf("revenue by month: %s", r.Raw)
	}
	e2ekit.Expect(t, call(t, "GET", "/reports/revenue?from="+day+"&to=2000-01-01", nil, fin), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "GET", "/reports/revenue?from="+day, nil, fin), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "GET", "/reports/players?sort=luck&from="+day+"&to="+day, nil, fin), 400, "InvalidRequest")

	r = call(t, "GET", "/reports/games?from="+day+"&to="+day, nil, fin)
	e2ekit.Expect(t, r, 200, "")
	// by year, the games of five years (over 400 days) go with the summary
	year, _ := strconv.Atoi(day[:4])
	years := "from=" + strconv.Itoa(year-4) + "-01-01&to=" + strconv.Itoa(year) + "-12-31"
	r = call(t, "GET", "/reports/revenue?group=year&"+years, nil, fin)
	e2ekit.Expect(t, r, 200, "")
	r.Into(t, &rev)
	if len(rev) != 5 || rev[4].Period != day[:4] {
		t.Fatalf("revenue by year: %s", r.Raw)
	}
	e2ekit.Expect(t, call(t, "GET", "/reports/games?group=year&"+years, nil, fin), 200, "")
	e2ekit.Expect(t, call(t, "GET", "/reports/games?"+years, nil, fin), 400, "InvalidRequest")
	if res := download(t, fin, "/reports/games?format=csv&group=year&"+years); !strings.HasPrefix(res.Body, "\xEF\xBB\xBFgame_code,") {
		t.Fatalf("games csv: %q", res.Body)
	}

	r = call(t, "GET", "/reports/players?sort=bets&limit=100&from="+day+"&to="+day, nil, fin)
	e2ekit.Expect(t, r, 200, "")
	var players []playerRow
	r.Into(t, &players)
	for i, pl := range players {
		if pl.Rank != i+1 || (i > 0 && pl.Bets > players[i-1].Bets) {
			t.Fatalf("players: %s", r.Raw)
		}
	}
	if len(players) > 0 && players[0].Email == "" {
		t.Fatalf("players without member: %s", r.Raw)
	}

	r = call(t, "GET", "/reports/payments?by=pack&from="+day+"&to="+day, nil, fin)
	e2ekit.Expect(t, r, 200, "")
	var pays []paymentRow
	r.Into(t, &pays)
	for _, row := range pays {
		if row.Period != day || row.PackCode == "" {
			t.Fatalf("payments by pack: %s", r.Raw)
		}
	}

	before := financeAudit(t, "report.export", "report", "revenue")
	res := download(t, fin, "/reports/revenue?format=csv&group=day&from="+day+"&to="+day)
	if res.Header.Get("Content-Type") != "text/csv; charset=utf-8" ||
		res.Header.Get("Content-Disposition") != `attachment; filename="revenue_`+day+`_`+day+`.csv"` {
		t.Fatalf("csv headers: %v", res.Header)
	}
	lines := strings.Split(strings.TrimSpace(res.Body), "\n")
	if !strings.HasPrefix(lines[0], "\xEF\xBB\xBFperiod,bets,wins,ggr,rtp,bonuses,ngr") || len(lines) != 2 ||
		!strings.HasPrefix(lines[1], day+",") {
		t.Fatalf("csv: %q", res.Body)
	}
	if financeAudit(t, "report.export", "report", "revenue") != before+1 {
		t.Fatal("the export is not in the audit log")
	}
	res = download(t, fin, "/reports/payments?format=csv&by=pack&from="+day+"&to="+day)
	if !strings.HasPrefix(res.Body, "\xEF\xBB\xBFperiod,pack_code,created,paid,paid_amount_twd") {
		t.Fatalf("payments csv: %q", res.Body)
	}
}

func financeAudit(t *testing.T, action, targetType, target string) int64 {
	t.Helper()
	r := call(t, "GET", "/audit-logs?action="+action+"&target_type="+targetType+"&target_id="+target, nil, superAdmin(t))
	e2ekit.Expect(t, r, 200, "")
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
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range a.auth() {
		req.Header.Set(k, v)
	}
	res, err := e2ekit.HTTP.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("%s: %d %s", path, res.StatusCode, b)
	}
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
	e2ekit.Expect(t, r, 201, "")
	var o struct {
		ID     string `json:"id"`
		PayURL string `json:"pay_url"`
	}
	r.Into(t, &o)
	u, _ := url.Parse(o.PayURL)
	noRedirect := &http.Client{Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noRedirect.PostForm(strings.Split(o.PayURL, "?")[0], url.Values{"t": {u.Query().Get("t")}, "action": {"pay_wrong"}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("pay_wrong: %d", res.StatusCode)
	}

	e2ekit.Expect(t, call(t, "POST", "/reconciliations", map[string]any{"day": day, "kind": "cash"}, fin), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "POST", "/reconciliations", map[string]any{"day": "14-12-2026", "kind": "provider"}, fin), 400, "InvalidRequest")
	r = call(t, "POST", "/reconciliations", map[string]any{"day": day, "kind": "provider"}, fin)
	e2ekit.Expect(t, r, 200, "")
	var run adminRun
	r.Into(t, &run)
	if run.Day != day || run.Kind != "provider" || run.StartedBy != "admin:"+fin.ID {
		t.Fatalf("run: %s", r.Raw)
	}
	if financeAudit(t, "recon.start", "recon_run", run.ID) != 1 {
		t.Fatal("the run is not in the audit log")
	}
	deadline := time.Now().Add(30 * time.Second)
	for run.Status == "running" {
		if time.Now().After(deadline) {
			t.Fatalf("run %s still running", run.ID)
		}
		time.Sleep(200 * time.Millisecond)
		r = call(t, "GET", "/reconciliations/"+run.ID, nil, fin)
		e2ekit.Expect(t, r, 200, "")
		r.Into(t, &run)
	}
	if run.Status != "done" {
		t.Fatalf("run: %s", r.Raw)
	}
	r = call(t, "GET", "/reconciliations?kind=provider&from="+day+"&to="+day, nil, fin)
	e2ekit.Expect(t, r, 200, "")
	if total(t, r) < 1 {
		t.Fatalf("runs: %s", r.Raw)
	}

	r = call(t, "GET", "/reconciliations/"+run.ID+"/items?status=open", nil, fin)
	e2ekit.Expect(t, r, 200, "")
	var list []adminItem
	r.Into(t, &list)
	var it *adminItem
	for i := range list {
		if list[i].OrderID == o.ID && list[i].Issue == "not_paid_here" {
			it = &list[i]
		}
	}
	if it == nil {
		t.Fatalf("no issue for order %s: %s", o.ID, r.Raw)
	}
	e2ekit.Expect(t, call(t, "POST", "/reconciliations/items/"+it.ID+"/resolve", map[string]any{"note": "  "}, fin), 400, "InvalidRequest")
	r = call(t, "POST", "/reconciliations/items/"+it.ID+"/resolve", map[string]any{"note": "e2e refunded"}, fin)
	e2ekit.Expect(t, r, 200, "")
	var done adminItem
	r.Into(t, &done)
	if done.Status != "resolved" || done.Note != "e2e refunded" || done.ResolvedBy != "admin:"+fin.ID {
		t.Fatalf("resolved: %s", r.Raw)
	}
	e2ekit.Expect(t, call(t, "POST", "/reconciliations/items/"+it.ID+"/resolve", map[string]any{"note": "again"}, fin), 409, "Conflict")
	if financeAudit(t, "recon.resolve", "recon_item", it.ID) != 1 {
		t.Fatal("the resolve is not in the audit log once")
	}
	e2ekit.Expect(t, call(t, "GET", "/reconciliations/999999999", nil, fin), 404, "NotFound")
}
