//go:build e2e

// End-to-end tests of the payment service against a running stack
// (task docker:up):
//
//	task payment:e2e
//
// AUTH_URL (http://localhost:8081), PLATFORM_URL (http://localhost:8087),
// PAYMENT_URL (http://localhost:8086), MAILPIT_URL (http://127.0.0.1:8025)
// and SECRETS_DIR (<repo>/.secrets) can be overridden.
package e2e

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/stretchr/testify/require"
)

var paymentURL = e2ekit.Env("PAYMENT_URL", "http://localhost:8086")

const credit = 100 // cents

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// ------------------------------------------------------------------ orders

type order struct {
	ID         string
	PackCode   string `json:"pack_code"`
	Amount     int64
	Credits    int64
	Status     string
	PayURL     string     `json:"pay_url"`
	PaidAt     *time.Time `json:"paid_at"`
	CreditedAt *time.Time `json:"credited_at"`
}

func createOrder(t *testing.T, p e2ekit.Player, pack string) order {
	t.Helper()
	r := e2ekit.Call(t, "POST", paymentURL+"/api/payment/v1/orders", map[string]any{"pack": pack}, e2ekit.Bearer(p.Access))
	require.Equal(t, 201, r.Status, "%s", r.Raw)
	var o order
	r.Into(t, &o)
	return o
}

func getOrder(t *testing.T, p e2ekit.Player, id string) order {
	t.Helper()
	r := e2ekit.Call(t, "GET", paymentURL+"/api/payment/v1/orders/"+id, nil, e2ekit.Bearer(p.Access))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var o order
	r.Into(t, &o)
	return o
}

// waitStatus polls the order until it has status want.
func waitStatus(t *testing.T, p e2ekit.Player, id, want string, within time.Duration) order {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		o := getOrder(t, p, id)
		if o.Status == want {
			return o
		}
		require.False(t, time.Now().After(deadline), "order %s: status %q, want %q", id, o.Status, want)
		time.Sleep(100 * time.Millisecond)
	}
}

// notify sends a provider callback signed like the mock provider does
// (HMAC-SHA256 over the sorted parameters). key "" uses the real secret.
// tradeNo "" makes one up: the provider has no such trade.
func notify(t *testing.T, orderID string, amount int64, status, key, tradeNo string) (int, string) {
	t.Helper()
	if tradeNo == "" {
		tradeNo = "E2E" + itoa(time.Now().UnixNano())
	}
	v := url.Values{"order_id": {orderID}, "amount": {itoa(amount)}, "status": {status}, "trade_no": {tradeNo}}
	return post(t, "/api/payment/v1/mock/notify", v, key)
}

// post signs v like the mock provider (key "" is the real secret) and posts
// it to path; it returns the status and body.
func post(t *testing.T, path string, v url.Values, key string) (int, string) {
	t.Helper()
	if key == "" {
		key = e2ekit.Secret(t, "payment-mock.key")
	}
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, len(keys))
	for i, k := range keys {
		pairs[i] = k + "=" + v.Get(k)
	}
	h := hmac.New(sha256.New, []byte(key))
	h.Write([]byte(strings.Join(pairs, "&")))
	v.Set("sig", hex.EncodeToString(h.Sum(nil)))
	res, err := e2ekit.HTTP.PostForm(paymentURL+path, v)
	require.NoError(t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// checkout presses pay or fail on the order's mock checkout page: the
// provider records the trade and sends its callback.
func checkout(t *testing.T, o order, action string) {
	t.Helper()
	u, _ := url.Parse(o.PayURL)
	base := strings.Split(o.PayURL, "?")[0]
	require.EqualValues(t, http.StatusSeeOther, postForm(t, base, url.Values{"t": {u.Query().Get("t")}, "action": {action}}))
}

// providerTrade asks the mock provider, as payment does, what it recorded
// for the order: status and trade number.
func providerTrade(t *testing.T, orderID string) (string, string) {
	t.Helper()
	code, body := post(t, "/api/payment/v1/mock/query", url.Values{"order_id": {orderID}, "nonce": {"e2e"}}, "")
	require.Equal(t, 200, code, "query: %s", body)
	v, _ := url.ParseQuery(body)
	return v.Get("status"), v.Get("trade_no")
}

func get(t *testing.T, u string) (int, string) {
	t.Helper()
	res, err := e2ekit.HTTP.Get(u)
	require.NoError(t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func postForm(t *testing.T, u string, v url.Values) int {
	t.Helper()
	res, err := e2ekit.HTTP.PostForm(u, v)
	require.NoError(t, err)
	res.Body.Close()
	return res.StatusCode
}

// depositEntries returns the player's deposit ledger entries in platform.
func depositEntries(t *testing.T, p e2ekit.Player) []ledgerEntry {
	t.Helper()
	res, err := e2ekit.PlatformWallets(t).ListLedger(context.Background(), &platformv1.ListLedgerRequest{
		UserId: e2ekit.UserID(t, p.ID), Type: platformv1.LedgerType_LEDGER_TYPE_DEPOSIT})
	require.NoError(t, err)
	list := make([]ledgerEntry, len(res.GetEntries()))
	for i, e := range res.GetEntries() {
		list[i] = ledgerEntry{Amount: e.GetAmount(), RefType: e.GetRefType(), RefID: e.GetRefId(), Remark: e.GetRemark()}
	}
	return list
}

type ledgerEntry struct {
	Amount  int64
	RefType string
	RefID   string
	Remark  string
}
