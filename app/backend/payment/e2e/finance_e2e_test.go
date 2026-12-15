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

	"github.com/stretchr/testify/require"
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
	require.NoError(t, err)
	return time.Now().In(loc).Format(time.DateOnly)
}

// reconcile starts a run and waits for it to finish.
func reconcile(t *testing.T, h map[string]string, day, kind string) reconRun {
	t.Helper()
	r := e2ekit.Call(t, "POST", paymentURL+"/internal/v1/reconciliations",
		map[string]any{"day": day, "kind": kind, "operator": "admin:e2e"}, h)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var run reconRun
	r.Into(t, &run)
	deadline := time.Now().Add(30 * time.Second)
	for run.Status == "running" {
		require.False(t, time.Now().After(deadline), "run %s still running", run.ID)
		time.Sleep(200 * time.Millisecond)
		r = e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reconciliations/"+run.ID, nil, h)
		require.Equal(t, 200, r.Status, "%s", r.Raw)
		r.Into(t, &run)
	}
	require.Equal(t, "done", run.Status, "run")
	require.EqualValues(t, day, run.Day, "run")
	require.EqualValues(t, kind, run.Kind, "run")
	return run
}

func items(t *testing.T, h map[string]string, runID, status string) map[string]reconItem {
	t.Helper()
	r := e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reconciliations/"+runID+"/items?status="+status, nil, h)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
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
	require.Equal(t, "paid", status, "pay_lost: provider")
	require.Equal(t, "pending", getOrder(t, p, lost.ID).Status, "pay_lost: provider")
	// the checkout page shows the provider's side
	_, page := get(t, lost.PayURL)
	require.Contains(t, page, "paid, TWD 100", "checkout page after pay_lost: %s", page)
	require.NotContains(t, page, `value="pay"`, "checkout page after pay_lost: %s", page)

	wrong := createOrder(t, p, "pack_500")
	checkout(t, wrong, "pay_wrong")
	status, wrongTrade := providerTrade(t, wrong.ID)
	require.Equal(t, "paid", status, "pay_wrong: provider")
	require.Equal(t, "pending", getOrder(t, p, wrong.ID).Status, "pay_wrong: provider")

	run := reconcile(t, h, day, "provider")
	open := items(t, h, run.ID, "open")
	_, ok := open["not_paid_here "+paidTrade]
	require.False(t, ok, "the paid order is an issue: %+v", open)
	it, ok := open["not_paid_here "+lostTrade]
	require.True(t, ok, "pay_lost issue %+v", it)
	require.EqualValues(t, lost.ID, it.OrderID, "pay_lost issue")
	require.Contains(t, string(it.Ours), `"status":"pending"`, "pay_lost issue %+v", it)
	w, ok := open["not_paid_here "+wrongTrade]
	require.True(t, ok, "pay_wrong issue %+v", w)
	require.Contains(t, string(w.Theirs), `"amount":501`, "pay_wrong issue %+v", w)

	// resolve one with a note; it stays resolved in the next run
	r := e2ekit.Call(t, "POST", paymentURL+"/internal/v1/reconciliations/items/"+w.ID+"/resolve",
		map[string]any{"note": "refunded at the provider", "operator": "admin:e2e"}, h)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	resp := e2ekit.Call(t, "POST", paymentURL+"/internal/v1/reconciliations/items/"+w.ID+"/resolve",
		map[string]any{"note": "again", "operator": "admin:e2e"}, h)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	run = reconcile(t, h, day, "provider")
	resolved := items(t, h, run.ID, "resolved")
	require.Equal(t, "refunded at the provider", resolved["not_paid_here "+wrongTrade].Note, "resolved")

	run = reconcile(t, h, day, "platform")
	all := items(t, h, run.ID, "")
	for k := range all {
		require.False(t, strings.HasSuffix(k, " "+paid.ID), "the credited order is an issue: %s", k)
	}
	require.True(t, run.Matched >= 1, "platform run %+v", run)

	// the run list has them, newest first
	r = e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reconciliations?from="+day+"&to="+day+"&kind=provider&size=5", nil, h)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var runs []reconRun
	r.Into(t, &runs)
	require.True(t, len(runs) >= 2, "runs %+v", runs)
	require.Equal(t, "provider", runs[0].Kind, "runs")
	id0, _ := strconv.ParseUint(runs[0].ID, 10, 64)
	id1, _ := strconv.ParseUint(runs[1].ID, 10, 64)
	require.True(t, id0 > id1, "not newest first: %+v", runs)

	for _, bad := range []map[string]any{
		{"day": day, "kind": "bank", "operator": "admin:e2e"},
		{"day": "2999-01-01", "kind": "provider", "operator": "admin:e2e"},
		{"day": day, "kind": "provider", "operator": "schedule"},
		{"day": day, "kind": "provider"},
	} {
		resp := e2ekit.Call(t, "POST", paymentURL+"/internal/v1/reconciliations", bad, h)
		require.Equal(t, 400, resp.Status, "%s", resp.Raw)
		require.Equal(t, "InvalidRequest", resp.Error.Code)
	}
	resp = e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reconciliations/999999999", nil, h)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reconciliations", nil, nil)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
}

// The statement, like the order query, answers signed requests only.
func TestStatementIsSigned(t *testing.T) {
	now := time.Now().UTC()
	v := url.Values{"from": {now.Add(-time.Hour).Format(time.RFC3339)}, "to": {now.Format(time.RFC3339)}, "nonce": {"e2e"}}
	code, _ := post(t, "/api/payment/v1/mock/statement", v, "not-the-secret")
	require.EqualValues(t, 403, code, "unsigned statement")
	v = url.Values{"from": {now.Add(-time.Hour).Format(time.RFC3339)}, "to": {now.Format(time.RFC3339)}, "nonce": {"e2e"}}
	code, body := post(t, "/api/payment/v1/mock/statement", v, "")
	require.EqualValues(t, 200, code, "signed statement")
	require.True(t, strings.HasPrefix(body, "["), "signed statement: %d %s", code, body)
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
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var rebuilt []struct {
		Day    string `json:"day"`
		Status string `json:"status"`
	}
	r.Into(t, &rebuilt)
	require.Len(t, rebuilt, 1, "rebuild: %s", r.Raw)
	require.EqualValues(t, day, rebuilt[0].Day, "rebuild: %s", r.Raw)
	require.Equal(t, "open", rebuilt[0].Status, "rebuild: %s", r.Raw)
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
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var days []cash
	r.Into(t, &days)
	require.Len(t, days, 1, "payments: %s", r.Raw)
	require.EqualValues(t, day, days[0].Period, "payments: %s", r.Raw)
	require.False(t, days[0].Closed, "payments: %s", r.Raw)
	require.True(t, days[0].PaidAmount >= 1000, "payments: %s", r.Raw)
	require.True(t, days[0].CreditedCredits >= 12000*credit, "payments: %s", r.Raw)
	require.True(t, days[0].Created >= 1, "payments: %s", r.Raw)
	r = e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reports/payments?from="+day+"&to="+day+"&by=pack", nil, h)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var packs []cash
	r.Into(t, &packs)
	found := false
	for _, c := range packs {
		found = found || (c.PackCode == "pack_1000" && c.PaidAmount >= 1000)
	}
	require.True(t, found, "by pack: %s", r.Raw)
	for _, bad := range []string{
		"?from=" + day,
		"?from=" + day + "&to=" + day + "&group=week",
		"?from=" + day + "&to=" + day + "&by=user",
		"?from=2020-01-01&to=2026-12-31",
	} {
		resp := e2ekit.Call(t, "GET", paymentURL+"/internal/v1/reports/payments"+bad, nil, h)
		require.Equal(t, 400, resp.Status, "%s", resp.Raw)
		require.Equal(t, "InvalidRequest", resp.Error.Code)
	}
}
