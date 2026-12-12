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

func TestNotify(t *testing.T) {
	h := e2ekit.Internal(t)
	p := e2ekit.NewPlayer(t, "pay")
	before := e2ekit.Balance(t, p)
	o := createOrder(t, p, "pack_500")

	// forged and mismatched callbacks are rejected
	if code, body := notify(t, o.ID, o.Amount, "success", "forged-secret"); code != 403 || body != "0|Forbidden" {
		t.Fatalf("forged notify: %d %s", code, body)
	}
	if code, _ := notify(t, o.ID, o.Amount+1, "success", ""); code != 400 {
		t.Fatalf("amount mismatch: %d", code)
	}
	if code, body := notify(t, "999999999999", o.Amount, "success", ""); code != 404 || body != "0|NotFound" {
		t.Fatalf("unknown order: %d %s", code, body)
	}
	if getOrder(t, p, o.ID).Status != "pending" || e2ekit.Balance(t, p) != before {
		t.Fatal("rejected callbacks must not credit")
	}

	if code, body := notify(t, o.ID, o.Amount, "success", ""); code != 200 || body != "1|OK" {
		t.Fatalf("notify: %d %s", code, body)
	}
	waitStatus(t, p, o.ID, "credited", 5*time.Second)
	want := before + 5500*credit
	if got := e2ekit.Balance(t, p); got != want {
		t.Fatalf("balance %d, want %d", got, want)
	}

	// the provider retries its callback: acknowledged, credited only once
	for i := 0; i < 3; i++ {
		if code, body := notify(t, o.ID, o.Amount, "success", ""); code != 200 || body != "1|OK" {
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

func TestFailedPayment(t *testing.T) {
	p := e2ekit.NewPlayer(t, "pay")
	before := e2ekit.Balance(t, p)
	o := createOrder(t, p, "pack_1000")

	if code, body := notify(t, o.ID, o.Amount, "fail", ""); code != 200 || body != "1|OK" {
		t.Fatalf("fail notify: %d %s", code, body)
	}
	if got := getOrder(t, p, o.ID); got.Status != "failed" || got.PaidAt != nil {
		t.Fatalf("after fail: %+v", got)
	}
	// a late success for a failed order credits nothing
	notify(t, o.ID, o.Amount, "success", "")
	if getOrder(t, p, o.ID).Status != "failed" || e2ekit.Balance(t, p) != before {
		t.Fatal("failed order was credited")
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
