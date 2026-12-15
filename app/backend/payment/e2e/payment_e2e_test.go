//go:build e2e

package e2e

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"slotdemo/pkg/e2ekit"
)

func TestPacks(t *testing.T) {
	p := e2ekit.NewPlayer(t, "pay")
	resp := e2ekit.Call(t, "GET", paymentURL+"/api/payment/v1/packs", nil, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)

	r := e2ekit.Call(t, "GET", paymentURL+"/api/payment/v1/packs", nil, e2ekit.Bearer(p.Access))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var packs []struct {
		Code           string
		Price, Credits int64
	}
	r.Into(t, &packs)
	require.Len(t, packs, 3, "packs: %s", r.Raw)
	require.Equal(t, "pack_100", packs[0].Code, "packs: %s", r.Raw)
	require.EqualValues(t, 100, packs[0].Price, "packs: %s", r.Raw)
	require.EqualValues(t, 1000*credit, packs[0].Credits, "packs: %s", r.Raw)
}

func TestCheckoutCreditsWallet(t *testing.T) {
	h := e2ekit.Internal(t)
	p := e2ekit.NewPlayer(t, "pay")
	before := e2ekit.Balance(t, p)

	o := createOrder(t, p, "pack_100")
	require.Equal(t, "pending", o.Status, "order")
	require.EqualValues(t, 100, o.Amount, "order")
	require.EqualValues(t, 1000*credit, o.Credits, "order")
	require.Contains(t, o.PayURL, "/api/payment/v1/mock/checkout/"+o.ID+"?t=", "order: %+v", o)
	resp := e2ekit.Call(t, "POST", paymentURL+"/api/payment/v1/orders", map[string]any{"pack": "nope"}, e2ekit.Bearer(p.Access))
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", paymentURL+"/api/payment/v1/orders", map[string]any{"pack": "pack_100"}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)

	// checkout page: needs the token from pay_url
	base := strings.Split(o.PayURL, "?")[0]
	code, _ := get(t, o.PayURL)
	require.EqualValues(t, 200, code, "checkout page")
	code, _ = get(t, base+"?t=forged")
	require.EqualValues(t, 403, code, "forged checkout token")
	require.EqualValues(t, 403, postForm(t, base, url.Values{"t": {"forged"}, "action": {"pay"}}).StatusCode, "forged checkout action")

	// pay: the order is credited to the platform wallet synchronously
	u, _ := url.Parse(o.PayURL)
	require.EqualValues(t, http.StatusSeeOther, postForm(t, base, url.Values{"t": {u.Query().Get("t")}, "action": {"pay"}}).StatusCode, "pay")
	o = waitStatus(t, p, o.ID, "credited", 5*time.Second)
	require.NotNil(t, o.PaidAt, "credited order without times: %+v", o)
	require.NotNil(t, o.CreditedAt, "credited order without times: %+v", o)
	require.EqualValues(t, before+1000*credit, e2ekit.Balance(t, p), "balance")
	entries := depositEntries(t, h, p)
	require.Len(t, entries, 1, "deposit ledger")
	require.EqualValues(t, o.ID, entries[0].RefID, "deposit ledger")
	require.EqualValues(t, 1000*credit, entries[0].Amount, "deposit ledger")

	// the checkout page now shows the final status and no buttons
	_, body := get(t, u.String())
	require.Contains(t, body, "credited", "checkout page after pay: %s", body)
	require.NotContains(t, body, `value="pay"`, "checkout page after pay: %s", body)
}

// A callback moves an order only once the provider's own records confirm
// it: one with the real signature but no payment behind it is refused.
func TestNotify(t *testing.T) {
	h := e2ekit.Internal(t)
	p := e2ekit.NewPlayer(t, "pay")
	before := e2ekit.Balance(t, p)
	o := createOrder(t, p, "pack_500")

	// forged, unconfirmed and mismatched callbacks are rejected
	code, body := notify(t, o.ID, o.Amount, "success", "forged-secret", "")
	require.EqualValues(t, 403, code, "forged notify")
	require.Equal(t, "0|Forbidden", body, "forged notify")
	code, body = notify(t, o.ID, o.Amount, "success", "", "")
	require.EqualValues(t, 400, code, "signed notify the provider never sent")
	require.Equal(t, "0|InvalidRequest", body, "signed notify the provider never sent")
	code, _ = notify(t, o.ID, o.Amount+1, "success", "", "")
	require.EqualValues(t, 400, code, "amount mismatch")
	code, body = notify(t, "999999999999", o.Amount, "success", "", "")
	require.EqualValues(t, 404, code, "unknown order")
	require.Equal(t, "0|NotFound", body, "unknown order")
	require.Equal(t, "pending", getOrder(t, p, o.ID).Status, "rejected callbacks must not credit")
	require.EqualValues(t, before, e2ekit.Balance(t, p), "rejected callbacks must not credit")

	checkout(t, o, "pay")
	waitStatus(t, p, o.ID, "credited", 5*time.Second)
	want := before + 5500*credit
	require.EqualValues(t, want, e2ekit.Balance(t, p), "balance")

	// the provider retries its callback: acknowledged, credited only once
	status, tradeNo := providerTrade(t, o.ID)
	require.Equal(t, "paid", status, "provider trade")
	require.NotEmpty(t, tradeNo, "provider trade: %s %s", status, tradeNo)
	for i := 0; i < 3; i++ {
		code, body := notify(t, o.ID, o.Amount, "success", "", tradeNo)
		require.Equal(t, 200, code, "repeated notify %d: %s", i, body)
		require.Equal(t, "1|OK", body, "repeated notify %d", i)
	}
	require.EqualValues(t, want, e2ekit.Balance(t, p), "repeated callback credited again")
	require.Len(t, depositEntries(t, h, p), 1, "want one deposit entry")
}

// The provider's query answers only signed questions.
func TestProviderQueryIsSigned(t *testing.T) {
	code, _ := post(t, "/api/payment/v1/mock/query", url.Values{"order_id": {"1"}, "nonce": {"x"}}, "forged-secret")
	require.EqualValues(t, 403, code, "unsigned query")
}

func TestFailedPayment(t *testing.T) {
	p := e2ekit.NewPlayer(t, "pay")
	before := e2ekit.Balance(t, p)
	o := createOrder(t, p, "pack_1000")

	checkout(t, o, "fail")
	got := getOrder(t, p, o.ID)
	require.Equal(t, "failed", got.Status, "after fail")
	require.Nil(t, got.PaidAt, "after fail: %+v", got)
	// a stale page's Pay button records no payment at the provider
	checkout(t, o, "pay")
	status, _ := providerTrade(t, o.ID)
	require.Equal(t, "failed", status, "provider recorded")
	// a late success for a failed order credits nothing
	notify(t, o.ID, o.Amount, "success", "", "")
	require.Equal(t, "failed", getOrder(t, p, o.ID).Status, "failed order was credited")
	require.EqualValues(t, before, e2ekit.Balance(t, p), "failed order was credited")
}

type limitView struct {
	Period        string `json:"period"`
	PlatformLimit int64  `json:"platform_limit"`
	OwnLimit      *int64 `json:"own_limit"`
	Limit         int64  `json:"limit"`
	Used          int64  `json:"used"`
	Remaining     int64  `json:"remaining"`
	Pending       *struct {
		OwnLimit    *int64    `json:"own_limit"`
		EffectiveAt time.Time `json:"effective_at"`
	} `json:"pending"`
}

func limits(t *testing.T, r e2ekit.Resp) map[string]limitView {
	t.Helper()
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var v struct{ Limits []limitView }
	r.Into(t, &v)
	out := map[string]limitView{}
	for _, l := range v.Limits {
		out[l.Period] = l
	}
	return out
}

func setLimits(t *testing.T, p e2ekit.Player, body map[string]any) e2ekit.Resp {
	t.Helper()
	return e2ekit.Call(t, "PATCH", paymentURL+"/api/payment/v1/limits", body, e2ekit.Bearer(p.Access))
}

// A player's own deposit limit refuses orders past it; a looser one waits a
// day, and setting the current one again cancels that. Changing one period
// leaves another's pending raise alone.
func TestDepositLimits(t *testing.T) {
	p := e2ekit.NewPlayer(t, "pay")
	l := limits(t, e2ekit.Call(t, "GET", paymentURL+"/api/payment/v1/limits", nil, e2ekit.Bearer(p.Access)))
	d := l["daily"]
	require.True(t, d.PlatformLimit > 0, "daily limit of a new player: %+v", d)
	require.Nil(t, d.OwnLimit, "daily limit of a new player: %+v", d)
	require.EqualValues(t, d.PlatformLimit, d.Limit, "daily limit of a new player")
	require.EqualValues(t, 0, d.Used, "daily limit of a new player")

	l = limits(t, setLimits(t, p, map[string]any{"daily": 600}))
	d = l["daily"]
	require.EqualValues(t, 600, d.Limit, "stricter limit")
	require.Nil(t, d.Pending, "stricter limit: %+v", d)
	createOrder(t, p, "pack_500")
	resp := e2ekit.Call(t, "POST", paymentURL+"/api/payment/v1/orders", map[string]any{"pack": "pack_500"},
		e2ekit.Bearer(p.Access))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "DepositLimitExceeded", resp.Error.Code)

	l = limits(t, setLimits(t, p, map[string]any{"daily": 5000}))
	d = l["daily"]
	require.EqualValues(t, 600, d.Limit, "looser limit waits a day")
	require.EqualValues(t, 500, d.Used, "looser limit waits a day")
	require.EqualValues(t, 100, d.Remaining, "looser limit waits a day")
	require.NotNil(t, d.Pending, "looser limit waits a day: %+v", d)
	require.EqualValues(t, 5000, *d.Pending.OwnLimit, "looser limit waits a day")
	require.True(t, time.Until(d.Pending.EffectiveAt) >= 23*time.Hour, "looser limit waits a day: %+v", d)
	l = limits(t, setLimits(t, p, map[string]any{"weekly": 2000}))
	require.EqualValues(t, 2000, l["weekly"].Limit, "another period's change dropped or moved the daily raise")
	require.NotNil(t, l["daily"].Pending, "another period's change dropped or moved the daily raise: %+v", l)
	require.WithinDuration(t, d.Pending.EffectiveAt, l["daily"].Pending.EffectiveAt, 0, "another period's change dropped or moved the daily raise")
	l = limits(t, setLimits(t, p, map[string]any{"daily": 600}))
	require.Nil(t, l["daily"].Pending, "setting the current limit again keeps the pending one: %+v", l["daily"])

	for _, bad := range []map[string]any{{"daily": 0}, {"daily": l["daily"].PlatformLimit + 1}, {}, {"yearly": 1}} {
		resp := setLimits(t, p, bad)
		require.Equal(t, 400, resp.Status, "%s", resp.Raw)
		require.Equal(t, "InvalidRequest", resp.Error.Code)
	}
}

func TestOrdersArePrivate(t *testing.T) {
	p := e2ekit.NewPlayer(t, "pay")
	other := e2ekit.NewPlayer(t, "pay")
	a := createOrder(t, p, "pack_100")
	b := createOrder(t, p, "pack_500")
	createOrder(t, other, "pack_100")

	resp := e2ekit.Call(t, "GET", paymentURL+"/api/payment/v1/orders/"+a.ID, nil, e2ekit.Bearer(other.Access))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)

	r := e2ekit.Call(t, "GET", paymentURL+"/api/payment/v1/orders", nil, e2ekit.Bearer(p.Access))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var list []order
	r.Into(t, &list)
	require.Len(t, list, 2, "orders (newest first, no pay_url): %s", r.Raw)
	require.EqualValues(t, b.ID, list[0].ID, "orders (newest first, no pay_url): %s", r.Raw)
	require.EqualValues(t, a.ID, list[1].ID, "orders (newest first, no pay_url): %s", r.Raw)
	require.Empty(t, list[0].PayURL, "orders (newest first, no pay_url): %s", r.Raw)
	require.EqualValues(t, 2, r.Page.Total, "page total: %s", r.Raw)
}
