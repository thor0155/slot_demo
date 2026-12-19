//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
	paymentv1 "slotdemo/pkg/pb/slotdemo/payment/v1"
	"slotdemo/pkg/pbx"

	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/grpcx"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
)

// reportToday is today's report day (REPORT_TIMEZONE of the stack).
func reportToday(t *testing.T) string {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Taipei")
	require.NoError(t, err)
	return time.Now().In(loc).Format(time.DateOnly)
}

// reconcile starts a run and waits for it to finish.
func reconcile(t *testing.T, rc paymentv1.ReconciliationServiceClient, day string, kind paymentv1.ReconKind) *paymentv1.ReconRun {
	t.Helper()
	ctx := context.Background()
	res, err := rc.StartRun(ctx, &paymentv1.StartRunRequest{Day: day, Kind: kind, Operator: "admin:e2e"})
	require.NoError(t, err)
	run := res.GetRun()
	deadline := time.Now().Add(30 * time.Second)
	for run.GetStatus() == paymentv1.ReconRunStatus_RECON_RUN_STATUS_RUNNING {
		require.False(t, time.Now().After(deadline), "run %d still running", run.GetId())
		time.Sleep(200 * time.Millisecond)
		got, err := rc.GetRun(ctx, &paymentv1.GetRunRequest{Id: run.GetId()})
		require.NoError(t, err)
		run = got.GetRun()
	}
	require.Equal(t, paymentv1.ReconRunStatus_RECON_RUN_STATUS_DONE, run.GetStatus(), "run %v", run)
	require.Equal(t, day, run.GetDay(), "run")
	require.Equal(t, kind, run.GetKind(), "run")
	return run
}

// items is a run's issues of a status (UNSPECIFIED for all) by issue and key.
func items(t *testing.T, rc paymentv1.ReconciliationServiceClient, runID uint64, status paymentv1.ReconItemStatus) map[string]*paymentv1.ReconItem {
	t.Helper()
	res, err := rc.ListItems(context.Background(), &paymentv1.ListItemsRequest{RunId: runID, Status: status})
	require.NoError(t, err)
	out := map[string]*paymentv1.ReconItem{}
	for _, it := range res.GetItems() {
		out[it.GetIssue()+" "+it.GetKey()] = it
	}
	return out
}

// field is a field of a side's record (JSON as MySQL keeps it).
func field(t *testing.T, record, name string) any {
	t.Helper()
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(record), &m), "record %q", record)
	return m[name]
}

func requireRefused(t *testing.T, err error, code codes.Code) {
	t.Helper()
	r, ok := grpcx.AsRefused(err)
	require.True(t, ok, "want a refusal, got %v", err)
	require.Equal(t, code, r.Status, "%v", err)
}

// The two odd checkout buttons charge at the provider without a paid order
// here; a provider reconciliation of today finds both, and a paid order
// matches. A platform reconciliation matches the credited order with its
// deposit.
func TestReconciliation(t *testing.T) {
	ctx := context.Background()
	p := e2ekit.NewPlayer(t, "recon")
	rc := paymentv1.NewReconciliationServiceClient(e2ekit.Payment(t))
	day := reportToday(t)
	const (
		provider = paymentv1.ReconKind_RECON_KIND_PROVIDER
		platform = paymentv1.ReconKind_RECON_KIND_PLATFORM
	)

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

	run := reconcile(t, rc, day, provider)
	open := items(t, rc, run.GetId(), paymentv1.ReconItemStatus_RECON_ITEM_STATUS_OPEN)
	_, ok := open["not_paid_here "+paidTrade]
	require.False(t, ok, "the paid order is an issue: %+v", open)
	it, ok := open["not_paid_here "+lostTrade]
	require.True(t, ok, "pay_lost issue %+v", it)
	require.Equal(t, lost.ID, strconv.FormatUint(it.GetOrderId(), 10), "pay_lost issue")
	require.Equal(t, "pending", field(t, it.GetOursJson(), "status"), "pay_lost issue %+v", it)
	w, ok := open["not_paid_here "+wrongTrade]
	require.True(t, ok, "pay_wrong issue %+v", w)
	require.EqualValues(t, 501, field(t, w.GetTheirsJson(), "amount"), "pay_wrong issue %+v", w)

	// resolve one with a note; it stays resolved in the next run
	_, err := rc.ResolveItem(ctx, &paymentv1.ResolveItemRequest{Id: w.GetId(), Note: "refunded at the provider", Operator: "admin:e2e"})
	require.NoError(t, err)
	_, err = rc.ResolveItem(ctx, &paymentv1.ResolveItemRequest{Id: w.GetId(), Note: "again", Operator: "admin:e2e"})
	requireRefused(t, err, codes.FailedPrecondition)
	run = reconcile(t, rc, day, provider)
	resolved := items(t, rc, run.GetId(), paymentv1.ReconItemStatus_RECON_ITEM_STATUS_RESOLVED)
	require.Equal(t, "refunded at the provider", resolved["not_paid_here "+wrongTrade].GetNote(), "resolved")

	run = reconcile(t, rc, day, platform)
	all := items(t, rc, run.GetId(), paymentv1.ReconItemStatus_RECON_ITEM_STATUS_UNSPECIFIED)
	for k := range all {
		require.False(t, strings.HasSuffix(k, " "+paid.ID), "the credited order is an issue: %s", k)
	}
	require.True(t, run.GetMatched() >= 1, "platform run %+v", run)

	// the run list has them, newest first
	list, err := rc.ListRuns(ctx, &paymentv1.ListRunsRequest{From: day, To: day, Kind: provider, Page: pbx.Request(1, 5)})
	require.NoError(t, err)
	runs := list.GetRuns()
	require.True(t, len(runs) >= 2, "runs %+v", runs)
	require.Equal(t, provider, runs[0].GetKind(), "runs")
	require.Greater(t, runs[0].GetId(), runs[1].GetId(), "not newest first: %+v", runs)

	for _, bad := range []*paymentv1.StartRunRequest{
		{Day: day, Kind: 99, Operator: "admin:e2e"},
		{Day: "2999-01-01", Kind: provider, Operator: "admin:e2e"},
		{Day: day, Kind: provider, Operator: "schedule"},
		{Day: day, Kind: provider},
	} {
		_, err := rc.StartRun(ctx, bad)
		requireRefused(t, err, codes.InvalidArgument)
	}
	_, err = rc.GetRun(ctx, &paymentv1.GetRunRequest{Id: 999999999})
	requireRefused(t, err, codes.NotFound)
}

// The internal API takes the internal token, over gRPC only.
func TestInternalAPIRefusesOutsiders(t *testing.T) {
	ctx := context.Background()
	resp := e2ekit.Call(t, "GET", paymentURL+"/internal/v1/orders", nil, e2ekit.Internal(t))
	require.Equal(t, 404, resp.Status, "the HTTP route is gone: %s", resp.Raw)

	for name, opts := range map[string][]grpc.DialOption{
		"no token":     nil,
		"wrong token":  {grpcx.WithInternalToken("wrong")},
		"player token": {grpcx.WithInternalToken(e2ekit.NewPlayer(t, "outsider").Access)},
	} {
		t.Run(name, func(t *testing.T) {
			cc := e2ekit.Dial(t, e2ekit.PaymentGrpcAddr, opts...)
			_, err := paymentv1.NewReconciliationServiceClient(cc).ListRuns(ctx, &paymentv1.ListRunsRequest{})
			requireRefused(t, err, codes.PermissionDenied)
		})
	}
}

// The order search finds a player's orders, as admin's records page asks.
func TestOrderSearch(t *testing.T) {
	p := e2ekit.NewPlayer(t, "search")
	o := createOrder(t, p, "pack_100")
	orders := paymentv1.NewOrderServiceClient(e2ekit.Payment(t))
	res, err := orders.ListOrders(context.Background(), &paymentv1.ListOrdersRequest{UserId: e2ekit.UserID(t, p.ID)})
	require.NoError(t, err)
	require.Len(t, res.GetOrders(), 1)
	got := res.GetOrders()[0]
	require.Equal(t, o.ID, strconv.FormatUint(got.GetId(), 10))
	require.Equal(t, paymentv1.OrderStatus_ORDER_STATUS_PENDING, got.GetStatus())
	require.Equal(t, "pack_100", got.GetPackCode())
	res, err = orders.ListOrders(context.Background(), &paymentv1.ListOrdersRequest{UserId: e2ekit.UserID(t, p.ID),
		Status: paymentv1.OrderStatus_ORDER_STATUS_CREDITED})
	require.NoError(t, err)
	require.Empty(t, res.GetOrders())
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
	ctx := context.Background()
	p := e2ekit.NewPlayer(t, "cash")
	reports := paymentv1.NewReportServiceClient(e2ekit.Payment(t))
	day := reportToday(t)
	o := createOrder(t, p, "pack_1000")
	checkout(t, o, "pay")
	waitStatus(t, p, o.ID, "credited", 10*time.Second)

	rb, err := reports.RebuildReport(ctx, &paymentv1.RebuildReportRequest{From: day, To: day})
	require.NoError(t, err)
	require.Len(t, rb.GetDays(), 1, "rebuild: %v", rb)
	require.Equal(t, day, rb.GetDays()[0].GetDay(), "rebuild: %v", rb)
	require.Equal(t, "open", rb.GetDays()[0].GetStatus(), "rebuild: %v", rb)

	res, err := reports.GetPaymentReport(ctx, &paymentv1.GetPaymentReportRequest{From: day, To: day})
	require.NoError(t, err)
	days := res.GetRows()
	require.Len(t, days, 1, "payments: %v", res)
	require.Equal(t, day, days[0].GetPeriod(), "payments: %v", res)
	require.False(t, days[0].GetClosed(), "payments: %v", res)
	require.True(t, days[0].GetPaidAmount() >= 1000, "payments: %v", res)
	require.True(t, days[0].GetCreditedCredits() >= 12000*credit, "payments: %v", res)
	require.True(t, days[0].GetCreated() >= 1, "payments: %v", res)
	res, err = reports.GetPaymentReport(ctx, &paymentv1.GetPaymentReportRequest{From: day, To: day, ByPack: true})
	require.NoError(t, err)
	found := false
	for _, c := range res.GetRows() {
		found = found || (c.GetPackCode() == "pack_1000" && c.GetPaidAmount() >= 1000)
	}
	require.True(t, found, "by pack: %v", res)
	for _, bad := range []*paymentv1.GetPaymentReportRequest{
		{From: day},
		{From: day, To: day, Group: 99},
		{From: "2020-01-01", To: "2026-12-31"},
	} {
		_, err := reports.GetPaymentReport(ctx, bad)
		requireRefused(t, err, codes.InvalidArgument)
	}
}
