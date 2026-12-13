//go:build e2e

package e2e

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
)

func TestPacks(t *testing.T) {
	p := e2ekit.NewPlayer(t, "pay")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", paymentURL+"/api/payment/v1/packs", nil, nil), 401, "")

	r := e2ekit.Call(t, "GET", paymentURL+"/api/payment/v1/packs", nil, e2ekit.Bearer(p.Access))
	e2ekit.Expect(t, r, 200, "")
	var packs []struct {
		Code           string
		Price, Credits int64
	}
	r.Into(t, &packs)
	if len(packs) != 3 || packs[0].Code != "pack_100" || packs[0].Price != 100 || packs[0].Credits != 1000*credit {
		t.Fatalf("packs: %s", r.Raw)
	}
}

func TestCheckoutCreditsWallet(t *testing.T) {
	h := e2ekit.Internal(t)
	p := e2ekit.NewPlayer(t, "pay")
	before := e2ekit.Balance(t, p)

	o := createOrder(t, p, "pack_100")
	if o.Status != "pending" || o.Amount != 100 || o.Credits != 1000*credit ||
		!strings.Contains(o.PayURL, "/api/payment/v1/mock/checkout/"+o.ID+"?t=") {
		t.Fatalf("order: %+v", o)
	}
	e2ekit.Expect(t, e2ekit.Call(t, "POST", paymentURL+"/api/payment/v1/orders", map[string]any{"pack": "nope"}, e2ekit.Bearer(p.Access)), 400, "InvalidRequest")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", paymentURL+"/api/payment/v1/orders", map[string]any{"pack": "pack_100"}, nil), 401, "")

	// checkout page: needs the token from pay_url
	base := strings.Split(o.PayURL, "?")[0]
	if code, _ := get(t, o.PayURL); code != 200 {
		t.Fatalf("checkout page %d", code)
	}
	if code, _ := get(t, base+"?t=forged"); code != 403 {
		t.Fatalf("forged checkout token: %d", code)
	}
	if res := postForm(t, base, url.Values{"t": {"forged"}, "action": {"pay"}}); res.StatusCode != 403 {
		t.Fatalf("forged checkout action: %d", res.StatusCode)
	}

	// pay: the order is credited to the platform wallet synchronously
	u, _ := url.Parse(o.PayURL)
	if res := postForm(t, base, url.Values{"t": {u.Query().Get("t")}, "action": {"pay"}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("pay: %d", res.StatusCode)
	}
	o = waitStatus(t, p, o.ID, "credited", 5*time.Second)
	if o.PaidAt == nil || o.CreditedAt == nil {
		t.Fatalf("credited order without times: %+v", o)
	}
	if got := e2ekit.Balance(t, p); got != before+1000*credit {
		t.Fatalf("balance %d, want %d", got, before+1000*credit)
	}
	entries := depositEntries(t, h, p)
	if len(entries) != 1 || entries[0].RefID != o.ID || entries[0].Amount != 1000*credit {
		t.Fatalf("deposit ledger: %+v", entries)
	}

	// the checkout page now shows the final status and no buttons
	if _, body := get(t, u.String()); !strings.Contains(body, "credited") || strings.Contains(body, `value="pay"`) {
		t.Fatalf("checkout page after pay: %s", body)
	}
}

// A callback moves an order only once the provider's own records confirm
// it: one with the real signature but no payment behind it is refused.
func TestNotify(t *testing.T) {
	h := e2ekit.Internal(t)
	p := e2ekit.NewPlayer(t, "pay")
	before := e2ekit.Balance(t, p)
	o := createOrder(t, p, "pack_500")

	// forged, unconfirmed and mismatched callbacks are rejected
	if code, body := notify(t, o.ID, o.Amount, "success", "forged-secret", ""); code != 403 || body != "0|Forbidden" {
		t.Fatalf("forged notify: %d %s", code, body)
	}
	if code, body := notify(t, o.ID, o.Amount, "success", "", ""); code != 400 || body != "0|InvalidRequest" {
		t.Fatalf("signed notify the provider never sent: %d %s", code, body)
	}
	if code, _ := notify(t, o.ID, o.Amount+1, "success", "", ""); code != 400 {
		t.Fatalf("amount mismatch: %d", code)
	}
	if code, body := notify(t, "999999999999", o.Amount, "success", "", ""); code != 404 || body != "0|NotFound" {
		t.Fatalf("unknown order: %d %s", code, body)
	}
	if getOrder(t, p, o.ID).Status != "pending" || e2ekit.Balance(t, p) != before {
		t.Fatal("rejected callbacks must not credit")
	}

	checkout(t, o, "pay")
	waitStatus(t, p, o.ID, "credited", 5*time.Second)
	want := before + 5500*credit
	if got := e2ekit.Balance(t, p); got != want {
		t.Fatalf("balance %d, want %d", got, want)
	}

	// the provider retries its callback: acknowledged, credited only once
	status, tradeNo := providerTrade(t, o.ID)
	if status != "paid" || tradeNo == "" {
		t.Fatalf("provider trade: %s %s", status, tradeNo)
	}
	for i := 0; i < 3; i++ {
		if code, body := notify(t, o.ID, o.Amount, "success", "", tradeNo); code != 200 || body != "1|OK" {
			t.Fatalf("repeated notify: %d %s", code, body)
		}
	}
	if got := e2ekit.Balance(t, p); got != want {
		t.Fatalf("repeated callback credited again: %d", got)
	}
	if n := len(depositEntries(t, h, p)); n != 1 {
		t.Fatalf("want one deposit entry, got %d", n)
	}
}

// The provider's query answers only signed questions.
func TestProviderQueryIsSigned(t *testing.T) {
	if code, _ := post(t, "/api/payment/v1/mock/query", url.Values{"order_id": {"1"}, "nonce": {"x"}}, "forged-secret"); code != 403 {
		t.Fatalf("unsigned query: %d", code)
	}
}

func TestFailedPayment(t *testing.T) {
	p := e2ekit.NewPlayer(t, "pay")
	before := e2ekit.Balance(t, p)
	o := createOrder(t, p, "pack_1000")

	checkout(t, o, "fail")
	if got := getOrder(t, p, o.ID); got.Status != "failed" || got.PaidAt != nil {
		t.Fatalf("after fail: %+v", got)
	}
	// a stale page's Pay button records no payment at the provider
	checkout(t, o, "pay")
	if status, _ := providerTrade(t, o.ID); status != "failed" {
		t.Fatalf("provider recorded %q for a failed order", status)
	}
	// a late success for a failed order credits nothing
	notify(t, o.ID, o.Amount, "success", "", "")
	if getOrder(t, p, o.ID).Status != "failed" || e2ekit.Balance(t, p) != before {
		t.Fatal("failed order was credited")
	}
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
	e2ekit.Expect(t, r, 200, "")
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
	if d := l["daily"]; d.PlatformLimit <= 0 || d.OwnLimit != nil || d.Limit != d.PlatformLimit || d.Used != 0 {
		t.Fatalf("daily limit of a new player: %+v", d)
	}

	l = limits(t, setLimits(t, p, map[string]any{"daily": 600}))
	if d := l["daily"]; d.Limit != 600 || d.Pending != nil {
		t.Fatalf("stricter limit: %+v", d)
	}
	createOrder(t, p, "pack_500")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", paymentURL+"/api/payment/v1/orders", map[string]any{"pack": "pack_500"},
		e2ekit.Bearer(p.Access)), 409, "DepositLimitExceeded")

	l = limits(t, setLimits(t, p, map[string]any{"daily": 5000}))
	d := l["daily"]
	if d.Limit != 600 || d.Used != 500 || d.Remaining != 100 || d.Pending == nil || *d.Pending.OwnLimit != 5000 ||
		time.Until(d.Pending.EffectiveAt) < 23*time.Hour {
		t.Fatalf("looser limit waits a day: %+v", d)
	}
	l = limits(t, setLimits(t, p, map[string]any{"weekly": 2000}))
	if l["weekly"].Limit != 2000 || l["daily"].Pending == nil || !l["daily"].Pending.EffectiveAt.Equal(d.Pending.EffectiveAt) {
		t.Fatalf("another period's change dropped or moved the daily raise: %+v", l)
	}
	if l = limits(t, setLimits(t, p, map[string]any{"daily": 600})); l["daily"].Pending != nil {
		t.Fatalf("setting the current limit again keeps the pending one: %+v", l["daily"])
	}

	for _, bad := range []map[string]any{{"daily": 0}, {"daily": l["daily"].PlatformLimit + 1}, {}, {"yearly": 1}} {
		e2ekit.Expect(t, setLimits(t, p, bad), 400, "InvalidRequest")
	}
}

func TestOrdersArePrivate(t *testing.T) {
	p := e2ekit.NewPlayer(t, "pay")
	other := e2ekit.NewPlayer(t, "pay")
	a := createOrder(t, p, "pack_100")
	b := createOrder(t, p, "pack_500")
	createOrder(t, other, "pack_100")

	e2ekit.Expect(t, e2ekit.Call(t, "GET", paymentURL+"/api/payment/v1/orders/"+a.ID, nil, e2ekit.Bearer(other.Access)), 404, "NotFound")

	r := e2ekit.Call(t, "GET", paymentURL+"/api/payment/v1/orders", nil, e2ekit.Bearer(p.Access))
	e2ekit.Expect(t, r, 200, "")
	var list []order
	r.Into(t, &list)
	if len(list) != 2 || list[0].ID != b.ID || list[1].ID != a.ID || list[0].PayURL != "" {
		t.Fatalf("orders (newest first, no pay_url): %s", r.Raw)
	}
	if r.Page.Total != 2 {
		t.Fatalf("page total: %s", r.Raw)
	}
}
