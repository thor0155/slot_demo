//go:build e2e

package e2e

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
)

type reconRun struct {
	ID      string `json:"id"`
	Day     string `json:"day"`
	Kind    string `json:"kind"`
	Status  string `json:"status"`
	Matched int64  `json:"matched"`
	Issues  int64  `json:"issues"`
	Error   string `json:"error"`
}

type reconItem struct {
	ID      string          `json:"id"`
	Issue   string          `json:"issue"`
	Key     string          `json:"key"`
	OrderID string          `json:"order_id"`
	TradeNo string          `json:"trade_no"`
	Status  string          `json:"status"`
	Note    string          `json:"note"`
	Ours    json.RawMessage `json:"ours"`
	Theirs  json.RawMessage `json:"theirs"`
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

// reconcile starts a run and waits for it to finish.
func reconcile(t *testing.T, h map[string]string, day, kind string) reconRun {
	t.Helper()
	r := e2ekit.Call(t, "POST", paymentURL+"/internal/v1/reconciliations",
		map[string]any{"day": day, "kind": kind, "operator": "admin:e2e"}, h)
	e2ekit.Expect(t, r, 200, "")
	var run reconRun
	r.Into(t, &run)
	deadline := time.Now().Add(30 * time.Second)
	for run.Status == "running" {
		if time.Now().After(deadline) {
			t.Fatalf("run %s still running", run.ID)
		}
		time.Sleep(200 * time.Millisecond)
		r = e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reconciliations/"+run.ID, nil, h)
		e2ekit.Expect(t, r, 200, "")
		r.Into(t, &run)
	}
	if run.Status != "done" || run.Day != day || run.Kind != kind {
		t.Fatalf("run %+v", run)
	}
	return run
}

func items(t *testing.T, h map[string]string, runID, status string) map[string]reconItem {
	t.Helper()
	r := e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reconciliations/"+runID+"/items?status="+status, nil, h)
	e2ekit.Expect(t, r, 200, "")
	var list []reconItem
	r.Into(t, &list)
	out := map[string]reconItem{}
	for _, it := range list {
		out[it.Issue+" "+it.Key] = it
	}
	return out
}

// The two odd checkout buttons charge at the provider without a paid order
// here; a provider reconciliation of today finds both, and a paid order
// matches. A platform reconciliation matches the credited order with its
// deposit.
func TestReconciliation(t *testing.T) {
	p := e2ekit.NewPlayer(t, "recon")
	h := e2ekit.Internal(t)
	day := reportToday(t)

	paid := createOrder(t, p, "pack_100")
	checkout(t, paid, "pay")
	paid = waitStatus(t, p, paid.ID, "credited", 10*time.Second)
	_, paidTrade := providerTrade(t, paid.ID)

	lost := createOrder(t, p, "pack_100")
	checkout(t, lost, "pay_lost")
	status, lostTrade := providerTrade(t, lost.ID)
	if status != "paid" || getOrder(t, p, lost.ID).Status != "pending" {
		t.Fatalf("pay_lost: provider %s, order %s", status, getOrder(t, p, lost.ID).Status)
	}
	// the checkout page shows the provider's side
	if _, page := get(t, lost.PayURL); !strings.Contains(page, "paid, TWD 100") || strings.Contains(page, `value="pay"`) {
		t.Fatalf("checkout page after pay_lost: %s", page)
	}

	wrong := createOrder(t, p, "pack_500")
	checkout(t, wrong, "pay_wrong")
	status, wrongTrade := providerTrade(t, wrong.ID)
	if status != "paid" || getOrder(t, p, wrong.ID).Status != "pending" {
		t.Fatalf("pay_wrong: provider %s", status)
	}

	run := reconcile(t, h, day, "provider")
	open := items(t, h, run.ID, "open")
	if _, ok := open["not_paid_here "+paidTrade]; ok {
		t.Fatalf("the paid order is an issue: %+v", open)
	}
	it, ok := open["not_paid_here "+lostTrade]
	if !ok || it.OrderID != lost.ID || !strings.Contains(string(it.Ours), `"status":"pending"`) {
		t.Fatalf("pay_lost issue %+v", it)
	}
	w, ok := open["not_paid_here "+wrongTrade]
	if !ok || !strings.Contains(string(w.Theirs), `"amount":501`) {
		t.Fatalf("pay_wrong issue %+v", w)
	}

	// resolve one with a note; it stays resolved in the next run
	r := e2ekit.Call(t, "POST", paymentURL+"/internal/v1/reconciliations/items/"+w.ID+"/resolve",
		map[string]any{"note": "refunded at the provider", "operator": "admin:e2e"}, h)
	e2ekit.Expect(t, r, 200, "")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", paymentURL+"/internal/v1/reconciliations/items/"+w.ID+"/resolve",
		map[string]any{"note": "again", "operator": "admin:e2e"}, h), 409, "Conflict")
	run = reconcile(t, h, day, "provider")
	resolved := items(t, h, run.ID, "resolved")
	if got := resolved["not_paid_here "+wrongTrade]; got.Note != "refunded at the provider" {
		t.Fatalf("resolved %+v", resolved)
	}

	run = reconcile(t, h, day, "platform")
	all := items(t, h, run.ID, "")
	for k := range all {
		if strings.HasSuffix(k, " "+paid.ID) {
			t.Fatalf("the credited order is an issue: %s", k)
		}
	}
	if run.Matched < 1 {
		t.Fatalf("platform run %+v", run)
	}

	// the run list has them, newest first
	r = e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reconciliations?from="+day+"&to="+day+"&kind=provider&size=5", nil, h)
	e2ekit.Expect(t, r, 200, "")
	var runs []reconRun
	r.Into(t, &runs)
	if len(runs) < 2 || runs[0].Kind != "provider" {
		t.Fatalf("runs %+v", runs)
	}
	id0, _ := strconv.ParseUint(runs[0].ID, 10, 64)
	id1, _ := strconv.ParseUint(runs[1].ID, 10, 64)
	if id0 <= id1 {
		t.Fatalf("not newest first: %+v", runs)
	}

	for _, bad := range []map[string]any{
		{"day": day, "kind": "bank", "operator": "admin:e2e"},
		{"day": "2999-01-01", "kind": "provider", "operator": "admin:e2e"},
		{"day": day, "kind": "provider", "operator": "schedule"},
		{"day": day, "kind": "provider"},
	} {
		e2ekit.Expect(t, e2ekit.Call(t, "POST", paymentURL+"/internal/v1/reconciliations", bad, h), 400, "InvalidRequest")
	}
	e2ekit.Expect(t, e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reconciliations/999999999", nil, h), 404, "")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reconciliations", nil, nil), 403, "")
}

// The statement, like the order query, answers signed requests only.
func TestStatementIsSigned(t *testing.T) {
	now := time.Now().UTC()
	v := url.Values{"from": {now.Add(-time.Hour).Format(time.RFC3339)}, "to": {now.Format(time.RFC3339)}, "nonce": {"e2e"}}
	if code, _ := post(t, "/api/payment/v1/mock/statement", v, "not-the-secret"); code != 403 {
		t.Fatalf("unsigned statement: %d", code)
	}
	v = url.Values{"from": {now.Add(-time.Hour).Format(time.RFC3339)}, "to": {now.Format(time.RFC3339)}, "nonce": {"e2e"}}
	if code, body := post(t, "/api/payment/v1/mock/statement", v, ""); code != 200 || !strings.HasPrefix(body, "[") {
		t.Fatalf("signed statement: %d %s", code, body)
	}
}

// The cash report, rebuilt on demand, counts today's orders.
func TestCashReport(t *testing.T) {
	p := e2ekit.NewPlayer(t, "cash")
	h := e2ekit.Internal(t)
	day := reportToday(t)
	o := createOrder(t, p, "pack_1000")
	checkout(t, o, "pay")
	waitStatus(t, p, o.ID, "credited", 10*time.Second)

	r := e2ekit.Call(t, "POST", paymentURL+"/internal/v1/reports/rebuild", map[string]any{"from": day, "to": day}, h)
	e2ekit.Expect(t, r, 200, "")
	var rebuilt []struct {
		Day    string `json:"day"`
		Status string `json:"status"`
	}
	r.Into(t, &rebuilt)
	if len(rebuilt) != 1 || rebuilt[0].Day != day || rebuilt[0].Status != "open" {
		t.Fatalf("rebuild %s", r.Raw)
	}
	type cash struct {
		Period          string `json:"period"`
		PackCode        string `json:"pack_code"`
		Created         int64  `json:"created"`
		Paid            int64  `json:"paid"`
		PaidAmount      int64  `json:"paid_amount"`
		CreditedCredits int64  `json:"credited_credits"`
		Closed          bool   `json:"closed"`
	}
	r = e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reports/payments?from="+day+"&to="+day, nil, h)
	e2ekit.Expect(t, r, 200, "")
	var days []cash
	r.Into(t, &days)
	if len(days) != 1 || days[0].Period != day || days[0].Closed || days[0].PaidAmount < 1000 ||
		days[0].CreditedCredits < 12000*credit || days[0].Created < 1 {
		t.Fatalf("payments %s", r.Raw)
	}
	r = e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reports/payments?from="+day+"&to="+day+"&by=pack", nil, h)
	e2ekit.Expect(t, r, 200, "")
	var packs []cash
	r.Into(t, &packs)
	found := false
	for _, c := range packs {
		found = found || (c.PackCode == "pack_1000" && c.PaidAmount >= 1000)
	}
	if !found {
		t.Fatalf("by pack %s", r.Raw)
	}
	for _, bad := range []string{
		"?from=" + day,
		"?from=" + day + "&to=" + day + "&group=week",
		"?from=" + day + "&to=" + day + "&by=user",
		"?from=2020-01-01&to=2026-12-31",
	} {
		e2ekit.Expect(t, e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reports/payments"+bad, nil, h), 400, "InvalidRequest")
	}
}
