//go:build e2e

package e2e

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const credit = 100 // cents

func TestWalletSignupBonusAndGameConfig(t *testing.T) {
	p := newPlayer(t)
	if got := balance(t, p); got != 10000*credit {
		t.Fatalf("signup balance %d", got)
	}
	r := call(t, "GET", gameURL+"/api/game/v1/wallet/ledger", nil, bearer(p.Access))
	expect(t, r, 200, "")
	var entries []struct{ Type string }
	r.into(t, &entries)
	if len(entries) != 1 || entries[0].Type != "signup_bonus" {
		t.Fatalf("ledger: %s", r.raw)
	}

	r = call(t, "GET", gameURL+"/api/game/v1/games/"+game, nil, bearer(p.Access))
	expect(t, r, 200, "")
	var cfg struct {
		Bets    []int64
		Symbols []struct{ Name string }
	}
	r.into(t, &cfg)
	if len(cfg.Bets) == 0 || cfg.Bets[0] != credit || len(cfg.Symbols) != 10 {
		t.Fatalf("game config: %s", r.raw)
	}
	expect(t, call(t, "GET", gameURL+"/api/game/v1/lobby", nil, bearer(p.Access)), 200, "")
	expect(t, call(t, "GET", gameURL+"/api/game/v1/wallet", nil, nil), 401, "Unauthorized")
}

// A new player's first requests often arrive together (lobby + WS hello).
// Creating the wallet must not deadlock, and the signup bonus is paid once.
func TestWalletConcurrentFirstUse(t *testing.T) {
	p := newPlayer(t)
	const n = 16
	errs := make(chan string, n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := call(t, "GET", gameURL+"/api/game/v1/wallet", nil, bearer(p.Access))
			if r.Status != 200 {
				errs <- fmt.Sprintf("%d %s", r.Status, r.raw)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Errorf("first wallet access failed: %s", e)
	}
	if got := balance(t, p); got != 10000*credit {
		t.Fatalf("balance %d", got)
	}
	r := call(t, "GET", gameURL+"/api/game/v1/wallet/ledger", nil, bearer(p.Access))
	var entries []struct{ Type string }
	r.into(t, &entries)
	if len(entries) != 1 {
		t.Fatalf("want one signup entry, got %s", r.raw)
	}
}

func TestSpinOverWebSocket(t *testing.T) {
	p := newPlayer(t)
	w, wel := login(t, p)
	if wel.UserID != p.ID || wel.Balance != 10000*credit || len(wel.GamesState) != 1 {
		t.Fatalf("welcome: %+v", wel)
	}
	w.send(tPing, nil)
	w.expectMsg(tPong, nil)

	id := reqID()
	m := w.spin(id, credit)
	if m.Type != tSpinResult {
		t.Fatalf("spin: type %d %+v", m.Type, decode[wsError](t, m))
	}
	res := decode[spinResult](t, m)
	if res.ReqID != id || res.RoundID == "" || res.Bet != credit || len(res.Grid) != 30 {
		t.Fatalf("result: %+v", res)
	}
	var cascadeWin int64
	for _, c := range res.Cascades {
		for _, win := range c.Wins {
			cascadeWin += win.Amount
		}
	}
	if res.TotalWin > 0 && cascadeWin == 0 && res.FreeSpin == nil {
		t.Fatalf("win without cascades or scatters: %+v", res)
	}
	want := 10000*credit - credit + res.TotalWin
	if res.Balance != want || balance(t, p) != want {
		t.Fatalf("balance %d, want %d", res.Balance, want)
	}

	// retrying the same req_id returns the same round and moves no money
	again := decode[spinResult](t, w.spin(id, credit))
	if again.RoundID != res.RoundID || again.Balance != res.Balance || balance(t, p) != want {
		t.Fatalf("retry played again: %+v", again)
	}

	// history
	r := call(t, "GET", gameURL+"/api/game/v1/rounds", nil, bearer(p.Access))
	expect(t, r, 200, "")
	if r.Page.Total != 1 {
		t.Fatalf("rounds: %s", r.raw)
	}
	r = call(t, "GET", gameURL+"/api/game/v1/rounds/"+res.RoundID, nil, bearer(p.Access))
	expect(t, r, 200, "")
	if !strings.Contains(string(r.raw), `"cascades"`) {
		t.Fatalf("round detail: %s", r.raw)
	}
	types := map[string]int{}
	r = call(t, "GET", gameURL+"/api/game/v1/wallet/ledger", nil, bearer(p.Access))
	var entries []struct {
		Type  string
		RefID string `json:"ref_id"`
	}
	r.into(t, &entries)
	for _, e := range entries {
		types[e.Type]++
	}
	if types["bet"] != 1 || (res.TotalWin > 0) != (types["payout"] == 1) {
		t.Fatalf("ledger after spin: %s", r.raw)
	}

	// another player cannot read this round
	other := newPlayer(t)
	expect(t, call(t, "GET", gameURL+"/api/game/v1/rounds/"+res.RoundID, nil, bearer(other.Access)), 404, "NotFound")

	// invalid requests are answered with Error and keep the connection
	e := decode[wsError](t, w.spin(reqID(), 3*credit))
	if e.Code != "InvalidRequest" {
		t.Fatalf("bet 3: %+v", e)
	}
	e = decode[wsError](t, w.spin("bad id!", credit))
	if e.Code != "InvalidRequest" {
		t.Fatalf("bad req id: %+v", e)
	}
	w.send(tPing, nil)
	w.expectMsg(tPong, nil)
}

func TestHandshakeRejectsBadToken(t *testing.T) {
	w := dial(t)
	w.send(tHello, map[string]any{"token": "not-a-token"})
	m := w.read()
	if m.Type != tError || decode[wsError](t, m).Code != "InvalidToken" {
		t.Fatalf("want InvalidToken, got %d %s", m.Type, m.CloseReason)
	}
	if m = w.read(); !m.Closed || m.CloseReason != "handshake rejected" {
		t.Fatalf("connection should close as rejected, got %d %q", m.Type, m.CloseReason)
	}

	// the first message must be Hello: a spin without logging in is rejected
	w = dial(t)
	w.send(tSpinRequest, map[string]any{"req_id": reqID(), "game_code": game, "bet": credit})
	if m = w.read(); m.Type != tError || decode[wsError](t, m).Code != "InvalidRequest" {
		t.Fatalf("want InvalidRequest, got %d", m.Type)
	}
	if m = w.read(); !m.Closed {
		t.Fatalf("connection should close, got %d", m.Type)
	}
}

func TestLatestLoginKicksOldConnection(t *testing.T) {
	p := newPlayer(t)
	first, _ := login(t, p)
	_, _ = login(t, p)

	var kicked struct {
		Reason string `msgpack:"reason"`
	}
	first.expectMsg(tKicked, &kicked)
	if kicked.Reason != "duplicate_login" {
		t.Fatalf("kick reason %q", kicked.Reason)
	}
	if m := first.read(); !m.Closed {
		t.Fatalf("old connection should close, got %d", m.Type)
	}
}

func TestRevokedTokenCannotSpin(t *testing.T) {
	p := newPlayer(t)
	w, _ := login(t, p)
	// banning bumps the token version; the open connection must stop spinning
	expect(t, call(t, "PUT", authURL+"/internal/v1/users/"+p.ID+"/status", map[string]any{"status": "banned"}, internal(t)), 200, "")
	m := w.spin(reqID(), credit)
	if m.Type != tError || decode[wsError](t, m).Code != "InvalidToken" {
		t.Fatalf("want InvalidToken, got %d", m.Type)
	}
	if m = w.read(); !m.Closed {
		t.Fatalf("connection should close, got %d", m.Type)
	}
}

func TestMockPayment(t *testing.T) {
	p := newPlayer(t)
	w, _ := login(t, p)
	before := balance(t, p)

	r := call(t, "POST", gameURL+"/api/game/v1/payments", map[string]any{"pack": "pack_100"}, bearer(p.Access))
	expect(t, r, 201, "")
	var order struct {
		ID, Status string
		PayURL     string `json:"pay_url"`
		Amount     int64
		Credits    int64
	}
	r.into(t, &order)
	if order.Status != "pending" || order.Credits != 1000*credit || !strings.Contains(order.PayURL, "/mock/checkout/"+order.ID+"?t=") {
		t.Fatalf("order: %s", r.raw)
	}
	expect(t, call(t, "POST", gameURL+"/api/game/v1/payments", map[string]any{"pack": "nope"}, bearer(p.Access)), 400, "InvalidRequest")

	// checkout page: needs the token from pay_url
	page := get(t, order.PayURL)
	if page.StatusCode != 200 {
		t.Fatalf("checkout page %d", page.StatusCode)
	}
	if bad := get(t, strings.Split(order.PayURL, "?")[0]+"?t=forged"); bad.StatusCode != 403 {
		t.Fatalf("forged checkout token: %d", bad.StatusCode)
	}

	// forged and mismatched callbacks are rejected
	if code, _ := notify(t, order.ID, order.Amount, "success", "forged-secret"); code != 403 {
		t.Fatalf("forged notify: %d", code)
	}
	if code, _ := notify(t, order.ID, order.Amount+1, "success", ""); code != 400 {
		t.Fatalf("amount mismatch: %d", code)
	}
	if code, body := notify(t, "999999999999", order.Amount, "success", ""); code != 404 || body != "0|NotFound" {
		t.Fatalf("unknown order: %d %s", code, body)
	}
	if balance(t, p) != before {
		t.Fatal("rejected callbacks must not credit")
	}

	// pay on the checkout page
	u, _ := url.Parse(order.PayURL)
	form := url.Values{"t": {u.Query().Get("t")}, "action": {"pay"}}
	res, err := httpClient.PostForm(strings.Split(order.PayURL, "?")[0], form)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("pay: %d", res.StatusCode)
	}
	var upd struct {
		Balance int64  `msgpack:"balance"`
		Reason  string `msgpack:"reason"`
		RefID   string `msgpack:"ref_id"`
	}
	w.expectMsg(tBalanceUpdate, &upd)
	if upd.Reason != "deposit" || upd.RefID != order.ID || upd.Balance != before+1000*credit {
		t.Fatalf("balance push: %+v", upd)
	}
	r = call(t, "GET", gameURL+"/api/game/v1/payments/"+order.ID, nil, bearer(p.Access))
	r.into(t, &order)
	if order.Status != "paid" || balance(t, p) != before+1000*credit {
		t.Fatalf("after pay: %s", r.raw)
	}

	// the provider retries its callback: acknowledged, credited only once
	if code, body := notify(t, order.ID, order.Amount, "success", ""); code != 200 || body != "1|OK" {
		t.Fatalf("repeated notify: %d %s", code, body)
	}
	if balance(t, p) != before+1000*credit {
		t.Fatal("repeated callback credited again")
	}

	// a failed payment credits nothing
	r = call(t, "POST", gameURL+"/api/game/v1/payments", map[string]any{"pack": "pack_500"}, bearer(p.Access))
	r.into(t, &order)
	if code, _ := notify(t, order.ID, order.Amount, "fail", ""); code != 200 {
		t.Fatalf("fail notify: %d", code)
	}
	r = call(t, "GET", gameURL+"/api/game/v1/payments/"+order.ID, nil, bearer(p.Access))
	r.into(t, &order)
	if order.Status != "failed" || balance(t, p) != before+1000*credit {
		t.Fatalf("after fail: %s", r.raw)
	}
	other := newPlayer(t)
	expect(t, call(t, "GET", gameURL+"/api/game/v1/payments/"+order.ID, nil, bearer(other.Access)), 404, "NotFound")
}

func get(t *testing.T, u string) *http.Response {
	t.Helper()
	res, err := httpClient.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res
}

// notify sends a provider callback signed like the mock provider does
// (HMAC-SHA256 over the sorted parameters). key "" uses the real secret.
func notify(t *testing.T, orderID string, amount int64, status, key string) (int, string) {
	t.Helper()
	if key == "" {
		key = secret(t, "payment-mock.key")
	}
	v := url.Values{"order_id": {orderID}, "amount": {itoa(amount)}, "status": {status}, "trade_no": {"E2E" + itoa(time.Now().UnixNano())}}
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
	res, err := httpClient.PostForm(gameURL+"/api/game/v1/payments/mock/notify", v)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// The payment service credits paid orders through this endpoint and retries
// until it gets an answer, so an order is credited exactly once.
func TestInternalDeposit(t *testing.T) {
	p := newPlayer(t)
	w, _ := login(t, p)
	h := internal(t)
	before := balance(t, p)
	url := gameURL + "/internal/v1/wallets/" + p.ID + "/deposit"
	order := "e2e" + itoa(time.Now().UnixNano())
	body := map[string]any{"order_id": order, "amount": 5500 * credit, "remark": "pack_500"}

	// concurrent retries of the same order: one credit, the same entry for all
	const n = 8
	ids := make(chan string, n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := call(t, "POST", url, body, h)
			if r.Status != 200 {
				ids <- "status " + itoa(int64(r.Status)) + " " + string(r.raw)
				return
			}
			var e struct{ ID string }
			r.into(t, &e)
			ids <- e.ID
		}()
	}
	wg.Wait()
	close(ids)
	first := ""
	for id := range ids {
		if first == "" {
			first = id
		}
		if id != first || strings.HasPrefix(id, "status") {
			t.Fatalf("deposit retries got different answers: %q vs %q", first, id)
		}
	}
	if got := balance(t, p); got != before+5500*credit {
		t.Fatalf("balance %d, want %d", got, before+5500*credit)
	}
	// one push for the order; a duplicate from a retry would be read below in
	// place of the legacy order's push and fail its ref check
	type push struct {
		Balance int64  `msgpack:"balance"`
		Reason  string `msgpack:"reason"`
		RefID   string `msgpack:"ref_id"`
	}
	var upd push
	w.expectMsg(tBalanceUpdate, &upd)
	if upd.Reason != "deposit" || upd.RefID != order || upd.Balance != before+5500*credit {
		t.Fatalf("deposit push %+v", upd)
	}

	r := call(t, "GET", gameURL+"/internal/v1/ledger?user_id="+p.ID+"&type=deposit", nil, h)
	var entries []struct {
		ID      string
		Amount  int64
		RefType string `json:"ref_type"`
		RefID   string `json:"ref_id"`
		Remark  string
	}
	r.into(t, &entries)
	if len(entries) != 1 || entries[0].ID != first || entries[0].RefType != "payment" || entries[0].RefID != order || entries[0].Remark != "pack_500" {
		t.Fatalf("deposit ledger: %s", r.raw)
	}

	// the same order with another amount or another player is a conflict
	body["amount"] = 1 * credit
	expect(t, call(t, "POST", url, body, h), 409, "Conflict")
	other := newPlayer(t)
	body["amount"] = 5500 * credit
	expect(t, call(t, "POST", gameURL+"/internal/v1/wallets/"+other.ID+"/deposit", body, h), 409, "Conflict")
	if balance(t, other) != 10000*credit {
		t.Fatal("conflicting deposit credited the other player")
	}

	// The payment service numbers its orders independently, so its order N
	// must not be mistaken for game's legacy order N (credited under
	// deposit:{id}): same player, same amount, still credited.
	r = call(t, "POST", gameURL+"/api/game/v1/payments", map[string]any{"pack": "pack_100"}, bearer(p.Access))
	expect(t, r, 201, "")
	var legacy struct {
		ID      string
		Amount  int64
		Credits int64
	}
	r.into(t, &legacy)
	mid := balance(t, p) + legacy.Credits
	if code, _ := notify(t, legacy.ID, legacy.Amount, "success", ""); code != 200 {
		t.Fatalf("legacy notify: %d", code)
	}
	w.expectMsg(tBalanceUpdate, &upd)
	if upd.RefID != legacy.ID || upd.Balance != mid {
		t.Fatalf("want the legacy order's push, got %+v (a duplicate deposit push?)", upd)
	}
	r = call(t, "POST", url, map[string]any{"order_id": legacy.ID, "amount": legacy.Credits}, h)
	expect(t, r, 200, "")
	if got := balance(t, p); got != mid+legacy.Credits {
		t.Fatalf("payment order %s collided with legacy order: balance %d, want %d", legacy.ID, got, mid+legacy.Credits)
	}
	w.expectMsg(tBalanceUpdate, &upd)
	if upd.Reason != "deposit" || upd.RefID != legacy.ID || upd.Balance != mid+legacy.Credits {
		t.Fatalf("payment deposit push %+v", upd)
	}

	// bad requests, and the internal token is required
	expect(t, call(t, "POST", url, map[string]any{"order_id": order + "x", "amount": 0}, h), 400, "InvalidRequest")
	expect(t, call(t, "POST", url, map[string]any{"order_id": "not valid!", "amount": credit}, h), 400, "InvalidRequest")
	expect(t, call(t, "POST", url, map[string]any{"order_id": order + "y", "amount": credit}, nil), 403, "Forbidden")

	// conflicts and rejected requests pushed nothing (ends the connection)
	w.expectNoMsg(500 * time.Millisecond)
}

func TestInternalAdminAPI(t *testing.T) {
	p := newPlayer(t)
	w, _ := login(t, p)
	h := internal(t)
	before := balance(t, p)

	key := "e2e-adjust-" + itoa(time.Now().UnixNano())
	adj := map[string]any{"amount": 500 * credit, "reason": "goodwill", "idempotency_key": key, "operator": "e2e-admin"}
	r := call(t, "POST", gameURL+"/internal/v1/wallets/"+p.ID+"/adjust", adj, h)
	expect(t, r, 200, "")
	var entry struct {
		ID           string
		BalanceAfter int64 `json:"balance_after"`
	}
	r.into(t, &entry)
	if entry.BalanceAfter != before+500*credit {
		t.Fatalf("adjust: %s", r.raw)
	}
	var upd struct {
		Reason string `msgpack:"reason"`
	}
	w.expectMsg(tBalanceUpdate, &upd)
	if upd.Reason != "admin_adjust" {
		t.Fatalf("push reason %q", upd.Reason)
	}

	// retry: same entry, no second credit; reusing the key differently: conflict
	r = call(t, "POST", gameURL+"/internal/v1/wallets/"+p.ID+"/adjust", adj, h)
	var again struct{ ID string }
	r.into(t, &again)
	if again.ID != entry.ID || balance(t, p) != before+500*credit {
		t.Fatalf("adjust retry applied twice: %s", r.raw)
	}
	adj["amount"] = 1 * credit
	expect(t, call(t, "POST", gameURL+"/internal/v1/wallets/"+p.ID+"/adjust", adj, h), 409, "Conflict")

	// a debit beyond the balance is refused; then a spin cannot be afforded
	big := map[string]any{"amount": -(before + 501*credit), "reason": "too much", "idempotency_key": key + "-big", "operator": "e2e-admin"}
	expect(t, call(t, "POST", gameURL+"/internal/v1/wallets/"+p.ID+"/adjust", big, h), 409, "InsufficientBalance")
	drain := map[string]any{"amount": -(before + 500*credit), "reason": "drain", "idempotency_key": key + "-drain", "operator": "e2e-admin"}
	expect(t, call(t, "POST", gameURL+"/internal/v1/wallets/"+p.ID+"/adjust", drain, h), 200, "")
	if e := decode[wsError](t, w.spin(reqID(), credit)); e.Code != "InsufficientBalance" {
		t.Fatalf("broke spin: %+v", e)
	}

	// searches and stats
	r = call(t, "GET", gameURL+"/internal/v1/ledger?user_id="+p.ID+"&type=admin_adjust", nil, h)
	expect(t, r, 200, "")
	if r.Page.Total != 2 {
		t.Fatalf("admin ledger: %s", r.raw)
	}
	expect(t, call(t, "GET", gameURL+"/internal/v1/rounds?size=5", nil, h), 200, "")
	r = call(t, "GET", gameURL+"/internal/v1/stats/summary", nil, h)
	expect(t, r, 200, "")
	if !strings.Contains(string(r.raw), `"ggr"`) {
		t.Fatalf("summary: %s", r.raw)
	}

	// presence and kick
	r = call(t, "GET", gameURL+"/internal/v1/players/online", nil, h)
	expect(t, r, 200, "")
	if !strings.Contains(string(r.raw), `"`+p.ID+`"`) {
		t.Fatalf("online list misses the player: %s", r.raw)
	}
	expect(t, call(t, "POST", gameURL+"/internal/v1/players/"+p.ID+"/kick", nil, h), 200, "")
	var kicked struct {
		Reason string `msgpack:"reason"`
	}
	w.expectMsg(tKicked, &kicked)
	if kicked.Reason != "admin" {
		t.Fatalf("kick reason %q", kicked.Reason)
	}

	expect(t, call(t, "GET", gameURL+"/internal/v1/settings", nil, nil), 403, "Forbidden")
}

func TestMaintenanceBlocksSpins(t *testing.T) {
	h := internal(t)
	r := call(t, "GET", gameURL+"/internal/v1/settings", nil, h)
	var orig struct {
		Bets        []int64 `json:"bets"`
		Maintenance bool    `json:"maintenance"`
	}
	r.into(t, &orig)
	t.Cleanup(func() { call(t, "PUT", gameURL+"/internal/v1/settings", orig, h) })

	expect(t, call(t, "PUT", gameURL+"/internal/v1/settings", map[string]any{"bets": []int64{150}, "maintenance": false}, h), 400, "InvalidRequest")
	expect(t, call(t, "PUT", gameURL+"/internal/v1/settings", map[string]any{"bets": orig.Bets, "maintenance": true}, h), 200, "")

	p := newPlayer(t)
	w, _ := login(t, p)
	if e := decode[wsError](t, w.spin(reqID(), credit)); e.Code != "Maintenance" {
		t.Fatalf("spin in maintenance: %+v", e)
	}
}
