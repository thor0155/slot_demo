//go:build e2e

package e2e

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
)

const credit = 100 // cents

func TestGameConfig(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	r := e2ekit.Call(t, "GET", gameURL+"/api/game/v1/games/"+game, nil, e2ekit.Bearer(token(t, p)))
	e2ekit.Expect(t, r, 200, "")
	var cfg struct {
		Bets    []int64
		Symbols []struct{ Name string }
	}
	r.Into(t, &cfg)
	if len(cfg.Bets) == 0 || cfg.Bets[0] != credit || len(cfg.Symbols) != 10 {
		t.Fatalf("game config: %s", r.Raw)
	}
	e2ekit.Expect(t, e2ekit.Call(t, "GET", gameURL+"/api/game/v1/games/"+game, nil, nil), 401, "Unauthorized")
}

// Since phase 4.6.3 game takes only its own session tokens: auth's player
// token is refused over REST and WebSocket, and the lobby is platform's.
func TestPlayerTokenRefused(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", gameURL+"/api/game/v1/games/"+game, nil, e2ekit.Bearer(p.Access)), 401, "InvalidToken")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", gameURL+"/api/game/v1/rounds", nil, e2ekit.Bearer(p.Access)), 401, "InvalidToken")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", gameURL+"/api/game/v1/lobby", nil, e2ekit.Bearer(token(t, p))), 404, "")

	w := dial(t)
	w.send(tHello, map[string]any{"token": p.Access, "client_version": "e2e"})
	if m := w.read(); m.Type != tError || decode[wsError](t, m).Code != "InvalidToken" {
		t.Fatalf("want InvalidToken, got %d %s", m.Type, m.CloseReason)
	}
}

// A game session plays the game it was launched for (phase 4.6.4): its
// Welcome carries that game's state only, and other games are refused.
func TestSessionPlaysItsGame(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	tok := token(t, p)
	e2ekit.Expect(t, e2ekit.Call(t, "GET", gameURL+"/api/game/v1/games/"+game, nil, e2ekit.Bearer(tok)), 200, "")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", gameURL+"/api/game/v1/games/other-game", nil, e2ekit.Bearer(tok)), 404, "NotFound")

	w, wel := loginWith(t, tok)
	if len(wel.GamesState) != 1 || wel.GamesState[0].GameCode != game {
		t.Fatalf("welcome games %+v", wel.GamesState)
	}
	id := reqID()
	w.send(tSpinRequest, map[string]any{"req_id": id, "game_code": "other-game", "bet": credit})
	m := w.read()
	if e := decode[wsError](t, m); m.Type != tError || e.Code != "Forbidden" || e.ReqID != id {
		t.Fatalf("want Forbidden for %s, got %d %+v", id, m.Type, e)
	}
	// the connection stays usable for its own game
	if m := w.spin(reqID(), credit); m.Type != tSpinResult {
		t.Fatalf("spin after refusal: %d", m.Type)
	}
}

// The wallets moved to platform: game no longer serves them.
func TestWalletMovedToPlatform(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	h := e2ekit.Internal(t)
	tok := token(t, p)
	e2ekit.Expect(t, e2ekit.Call(t, "GET", gameURL+"/api/game/v1/wallet", nil, e2ekit.Bearer(tok)), 404, "")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", gameURL+"/api/game/v1/wallet/ledger", nil, e2ekit.Bearer(tok)), 404, "")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", gameURL+"/internal/v1/wallets/"+p.ID, nil, h), 404, "")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", gameURL+"/internal/v1/wallets/"+p.ID+"/deposit", map[string]any{"order_id": "1", "amount": credit}, h), 404, "")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", gameURL+"/internal/v1/ledger", nil, h), 404, "")
}

func TestSpinOverWebSocket(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	tok := token(t, p)
	w, wel := loginWith(t, tok)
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
	if res.Balance != want || e2ekit.Balance(t, p) != want {
		t.Fatalf("balance %d, want %d", res.Balance, want)
	}

	// retrying the same req_id returns the same round and moves no money
	again := decode[spinResult](t, w.spin(id, credit))
	if again.RoundID != res.RoundID || again.Balance != res.Balance || e2ekit.Balance(t, p) != want {
		t.Fatalf("retry played again: %+v", again)
	}

	// history
	r := e2ekit.Call(t, "GET", gameURL+"/api/game/v1/rounds", nil, e2ekit.Bearer(tok))
	e2ekit.Expect(t, r, 200, "")
	if r.Page.Total != 1 {
		t.Fatalf("rounds: %s", r.Raw)
	}
	r = e2ekit.Call(t, "GET", gameURL+"/api/game/v1/rounds/"+res.RoundID, nil, e2ekit.Bearer(tok))
	e2ekit.Expect(t, r, 200, "")
	if !strings.Contains(string(r.Raw), `"cascades"`) {
		t.Fatalf("round detail: %s", r.Raw)
	}
	// the bet and the win were moved in platform, under one round
	types := map[string]int{}
	refs := map[string]bool{}
	for _, e := range ledger(t, p, "") {
		types[e.Type]++
		if e.Type != "signup_bonus" {
			refs[e.RefType+" "+e.RefID] = true
		}
	}
	if types["bet"] != 1 || (res.TotalWin > 0) != (types["payout"] == 1) || len(refs) != 1 {
		t.Fatalf("ledger after spin: %v %v", types, refs)
	}

	// another player cannot read this round
	other := e2ekit.NewPlayer(t, "game")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", gameURL+"/api/game/v1/rounds/"+res.RoundID, nil, e2ekit.Bearer(token(t, other))), 404, "NotFound")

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
	p := e2ekit.NewPlayer(t, "game")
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

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Top-ups moved to the payment service: game no longer sells packs.
func TestPaymentsMovedOut(t *testing.T) {
	tok := token(t, e2ekit.NewPlayer(t, "game"))
	e2ekit.Expect(t, e2ekit.Call(t, "GET", gameURL+"/api/game/v1/payments/packs", nil, e2ekit.Bearer(tok)), 404, "")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", gameURL+"/api/game/v1/payments", map[string]any{"pack": "pack_100"}, e2ekit.Bearer(tok)), 404, "")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", gameURL+"/api/game/v1/payments/mock/notify", nil, nil), 404, "")
}

// A deposit credited in platform is pushed to the player's WebSocket once:
// platform sends game (provider slotdemo) a balance callback and game pushes it.
func TestDepositIsPushed(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	w, _ := login(t, p)
	h := e2ekit.Internal(t)
	before := e2ekit.Balance(t, p)
	order := "e2e" + itoa(time.Now().UnixNano())
	body := map[string]any{"order_id": order, "amount": 5500 * credit, "remark": "pack_500"}
	url := e2ekit.PlatformURL + "/internal/v1/wallets/" + p.ID + "/deposit"
	e2ekit.Expect(t, e2ekit.Call(t, "POST", url, body, h), 200, "")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", url, body, h), 200, "") // a retry writes no second entry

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
	// one entry, one push (ends the connection)
	w.expectNoMsg(time.Second)
}

// Only platform's signed callbacks reach game's callback endpoint.
func TestCallbackNeedsSignature(t *testing.T) {
	body := map[string]any{"event": "balance.changed", "ledger_id": "1", "user_id": "1", "type": "deposit"}
	url := gameURL + "/callbacks/v1/balance"
	e2ekit.Expect(t, e2ekit.Call(t, "POST", url, body, nil), 401, "Unauthorized")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", url, body, map[string]string{
		"X-Provider": "slotdemo", "X-Timestamp": itoa(time.Now().Unix()), "X-Signature": "00"}), 401, "Unauthorized")
}

func TestInternalAdminAPI(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	w, _ := login(t, p)
	h := e2ekit.Internal(t)
	before := e2ekit.Balance(t, p)

	// an admin bonus in platform is pushed
	key := "e2e-adjust-" + itoa(time.Now().UnixNano())
	adjURL := e2ekit.PlatformURL + "/internal/v1/wallets/" + p.ID + "/adjust"
	adj := map[string]any{"kind": "bonus", "amount": 500 * credit, "reason": "goodwill", "idempotency_key": key, "operator": "e2e-admin"}
	e2ekit.Expect(t, e2ekit.Call(t, "POST", adjURL, adj, h), 200, "")
	var upd struct {
		Balance int64  `msgpack:"balance"`
		Reason  string `msgpack:"reason"`
	}
	w.expectMsg(tBalanceUpdate, &upd)
	if upd.Reason != "bonus" || upd.Balance != before+500*credit {
		t.Fatalf("push %+v", upd)
	}

	// a spin the player cannot afford is refused by platform and leaves no round
	drain := map[string]any{"kind": "correction", "amount": -(before + 500*credit), "reason": "drain", "idempotency_key": key + "-drain", "operator": "e2e-admin"}
	e2ekit.Expect(t, e2ekit.Call(t, "POST", adjURL, drain, h), 200, "")
	w.expectMsg(tBalanceUpdate, &upd)
	if e := decode[wsError](t, w.spin(reqID(), credit)); e.Code != "InsufficientBalance" {
		t.Fatalf("broke spin: %+v", e)
	}
	r := e2ekit.Call(t, "GET", gameURL+"/internal/v1/rounds?user_id="+p.ID, nil, h)
	e2ekit.Expect(t, r, 200, "")
	if r.Page.Total != 0 {
		t.Fatalf("refused spin left a round: %s", r.Raw)
	}

	// searches and stats
	e2ekit.Expect(t, e2ekit.Call(t, "GET", gameURL+"/internal/v1/rounds?size=5", nil, h), 200, "")
	r = e2ekit.Call(t, "GET", gameURL+"/internal/v1/stats/summary", nil, h)
	e2ekit.Expect(t, r, 200, "")
	if !strings.Contains(string(r.Raw), `"ggr"`) {
		t.Fatalf("summary: %s", r.Raw)
	}

	// presence and kick
	r = e2ekit.Call(t, "GET", gameURL+"/internal/v1/players/online", nil, h)
	e2ekit.Expect(t, r, 200, "")
	if !strings.Contains(string(r.Raw), `"`+p.ID+`"`) {
		t.Fatalf("online list misses the player: %s", r.Raw)
	}
	e2ekit.Expect(t, e2ekit.Call(t, "POST", gameURL+"/internal/v1/players/"+p.ID+"/kick", nil, h), 200, "")
	var kicked struct {
		Reason string `msgpack:"reason"`
	}
	w.expectMsg(tKicked, &kicked)
	if kicked.Reason != "admin" {
		t.Fatalf("kick reason %q", kicked.Reason)
	}

	e2ekit.Expect(t, e2ekit.Call(t, "GET", gameURL+"/internal/v1/settings", nil, nil), 403, "Forbidden")
}

func TestMaintenanceBlocksSpins(t *testing.T) {
	h := e2ekit.Internal(t)
	r := e2ekit.Call(t, "GET", gameURL+"/internal/v1/settings", nil, h)
	var orig struct {
		Bets        []int64 `json:"bets"`
		Maintenance bool    `json:"maintenance"`
	}
	r.Into(t, &orig)
	t.Cleanup(func() { e2ekit.Call(t, "PUT", gameURL+"/internal/v1/settings", orig, h) })

	e2ekit.Expect(t, e2ekit.Call(t, "PUT", gameURL+"/internal/v1/settings", map[string]any{"bets": []int64{150}, "maintenance": false}, h), 400, "InvalidRequest")
	e2ekit.Expect(t, e2ekit.Call(t, "PUT", gameURL+"/internal/v1/settings", map[string]any{"bets": orig.Bets, "maintenance": true}, h), 200, "")

	p := e2ekit.NewPlayer(t, "game")
	w, _ := login(t, p)
	if e := decode[wsError](t, w.spin(reqID(), credit)); e.Code != "Maintenance" {
		t.Fatalf("spin in maintenance: %+v", e)
	}
}
