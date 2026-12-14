//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

	"github.com/nats-io/nats.go"
)

func TestHealth(t *testing.T) {
	for _, p := range []string{"/healthz", "/readyz"} {
		e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.PlatformURL+p, nil, nil), 200, "")
	}
}

func TestWalletNeedsLogin(t *testing.T) {
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/wallet", nil, nil), 401, "")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/wallet", nil, e2ekit.Bearer("nope")), 401, "")
}

func TestInternalNeedsToken(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/internal/v1/wallets/"+p.ID, nil, nil), 403, "Forbidden")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/internal/v1/wallets/"+p.ID, nil, map[string]string{"X-Internal-Token": "wrong"}), 403, "Forbidden")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/internal/v1/wallets/"+p.ID, nil, e2ekit.Internal(t)), 200, "")
	// the money calls are the provider API's, not internal ones any more
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/internal/v1/rounds/settle", map[string]any{}, e2ekit.Internal(t)), 404, "")
}

// A new player's first game requests reach the wallet together (game's
// Hello and the platform site's lobby): the signup bonus is paid once.
func TestWalletConcurrentFirstUse(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	h := e2ekit.Internal(t)
	const n = 16
	errs := make(chan string, n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/internal/v1/wallets/"+p.ID, nil, h); r.Status != 200 {
				errs <- fmt.Sprintf("%d %s", r.Status, r.Raw)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Errorf("first wallet read failed: %s", e)
	}
	if b := e2ekit.Balance(t, p); b != signupBonus {
		t.Fatalf("balance %d, want %d", b, signupBonus)
	}
	if list, total := ledger(t, p, ""); total != 1 || list[0].Type != "signup_bonus" {
		t.Fatalf("want one signup entry, got %d %+v", total, list)
	}
}

// Ids start at 1: user 0 must not get a wallet (the first look creates one).
func TestInternalRejectsZeroID(t *testing.T) {
	h := e2ekit.Internal(t)
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/internal/v1/wallets/0", nil, h), 400, "InvalidRequest")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/internal/v1/wallets/0/adjust", map[string]any{"amount": 1, "remark": "x"}, h), 400, "InvalidRequest")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/internal/v1/wallets/0/deposit", map[string]any{"order_id": "zero-id", "amount": 1}, h), 400, "InvalidRequest")
}

// The first look at a wallet creates it with the signup bonus, once.
func TestSignupBonus(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	if b := e2ekit.Balance(t, p); b != signupBonus {
		t.Fatalf("balance %d, want %d", b, signupBonus)
	}
	if b := e2ekit.Balance(t, p); b != signupBonus {
		t.Fatalf("second look: balance %d", b)
	}
	list, total := ledger(t, p, "")
	if total != 1 || list[0].Type != "signup_bonus" || list[0].Amount != signupBonus || list[0].BalanceAfter != signupBonus {
		t.Fatalf("ledger %d %+v", total, list)
	}
	r := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/internal/v1/wallets/"+p.ID, nil, e2ekit.Internal(t))
	e2ekit.Expect(t, r, 200, "")
	var w wallet
	r.Into(t, &w)
	if w.UserID != p.ID || w.Balance != signupBonus {
		t.Fatalf("internal wallet %+v", w)
	}
}

func TestSettle(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round := roundID()
	r := s.settle(t, s.settleBody(p, round, 5*credit, 12*credit))
	e2ekit.Expect(t, r, 200, "")
	var got settled
	r.Into(t, &got)
	want := int64(signupBonus - 5*credit + 12*credit)
	if got.Balance != want || got.BetEntry == "" || got.WinEntry == "" {
		t.Fatalf("settle %+v, want balance %d", got, want)
	}
	if b := e2ekit.Balance(t, p); b != want {
		t.Fatalf("balance %d, want %d", b, want)
	}

	// newest first: payout, bet, signup bonus
	list, total := ledger(t, p, "")
	if total != 3 {
		t.Fatalf("ledger total %d", total)
	}
	ref := s.game + ":" + round
	bet, win := list[1], list[0]
	if bet.Type != "bet" || bet.Amount != -5*credit || bet.BalanceAfter != signupBonus-5*credit || bet.RefType != "round" || bet.RefID != ref || bet.ID != got.BetEntry {
		t.Fatalf("bet entry %+v", bet)
	}
	if win.Type != "payout" || win.Amount != 12*credit || win.BalanceAfter != want || win.RefID != ref || win.ID != got.WinEntry {
		t.Fatalf("payout entry %+v", win)
	}
	if l, n := ledger(t, p, "type=bet"); n != 1 || l[0].ID != got.BetEntry {
		t.Fatalf("type filter %d %+v", n, l)
	}

	// a losing round writes only the bet
	r = s.settle(t, s.settleBody(p, roundID(), 2*credit, 0))
	e2ekit.Expect(t, r, 200, "")
	var lose settled
	r.Into(t, &lose)
	if lose.Balance != want-2*credit || lose.BetEntry == "" || lose.WinEntry != "" {
		t.Fatalf("losing round %+v", lose)
	}
}

// A retry answers the first settlement, even after the balance moved on.
func TestSettleIdempotent(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	body := s.settleBody(p, roundID(), 3*credit, 7*credit)
	var first settled
	r := s.settle(t, body)
	e2ekit.Expect(t, r, 200, "")
	r.Into(t, &first)

	e2ekit.Expect(t, s.settle(t, s.settleBody(p, roundID(), credit, 0)), 200, "") // another round in between

	var again settled
	r = s.settle(t, body)
	e2ekit.Expect(t, r, 200, "")
	r.Into(t, &again)
	if again != first {
		t.Fatalf("retry %+v, first %+v", again, first)
	}
	if b := e2ekit.Balance(t, p); b != signupBonus+4*credit-credit {
		t.Fatalf("balance %d: the retry moved money", b)
	}
}

// Concurrent retries of one round settle it once.
func TestSettleConcurrentRetries(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	body := s.settleBody(p, roundID(), 4*credit, 9*credit)
	const n = 8
	out := make([]settled, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := s.settle(t, body)
			if r.Status != 200 {
				t.Errorf("retry %d: %d %s", i, r.Status, r.Raw)
				return
			}
			r.Into(t, &out[i])
		}()
	}
	wg.Wait()
	for i := 1; i < n; i++ {
		if out[i] != out[0] {
			t.Fatalf("answers differ: %+v vs %+v", out[i], out[0])
		}
	}
	if b := e2ekit.Balance(t, p); b != signupBonus+5*credit {
		t.Fatalf("balance %d", b)
	}
	if _, total := ledger(t, p, ""); total != 3 {
		t.Fatalf("ledger total %d, want 3", total)
	}
}

// A retry that describes another settlement is refused and changes nothing.
func TestSettleConflict(t *testing.T) {
	s := newStage(t)
	p, other := s.player(t), s.player(t)
	round := roundID()
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, round, credit, 2*credit)), 200, "")
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, round, credit, 3*credit)), 409, "Conflict")
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, round, 2*credit, 2*credit)), 409, "Conflict")
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, round, credit, 0)), 409, "Conflict")
	e2ekit.Expect(t, s.settle(t, s.settleBody(other, round, credit, 2*credit)), 409, "Conflict")
	if b := e2ekit.Balance(t, p); b != signupBonus+credit {
		t.Fatalf("balance %d", b)
	}
	if b := e2ekit.Balance(t, other); b != signupBonus {
		t.Fatalf("other balance %d", b)
	}
	// the same round id in another game is another round
	b := s.settleBody(p, round, credit, 0)
	b["game_code"] = s.prov.AddGame(t, launchURL)
	e2ekit.Expect(t, s.settle(t, b), 200, "")
}

// An insufficient balance settles nothing, not even the win.
func TestSettleInsufficientBalance(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round := roundID()
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, round, signupBonus+credit, 100*credit)), 409, "InsufficientBalance")
	if b := e2ekit.Balance(t, p); b != signupBonus {
		t.Fatalf("balance %d", b)
	}
	if _, total := ledger(t, p, ""); total != 1 {
		t.Fatalf("ledger total %d", total)
	}
	// the round was not recorded, so it can be settled once affordable
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, round, signupBonus, 0)), 200, "")
	if b := e2ekit.Balance(t, p); b != 0 {
		t.Fatalf("balance %d", b)
	}
}

func TestSettleFreeSpin(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	body := s.settleBody(p, roundID(), 0, 6*credit)
	r := s.settle(t, body)
	e2ekit.Expect(t, r, 200, "")
	var got settled
	r.Into(t, &got)
	if got.Balance != signupBonus+6*credit || got.BetEntry != "" || got.WinEntry == "" {
		t.Fatalf("free spin %+v", got)
	}
	var again settled
	r = s.settle(t, body)
	e2ekit.Expect(t, r, 200, "")
	r.Into(t, &again)
	if again != got {
		t.Fatalf("retry %+v, first %+v", again, got)
	}
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, body["round_id"].(string), credit, 6*credit)), 409, "Conflict")

	// a free spin that wins nothing writes no ledger entry
	r = s.settle(t, s.settleBody(p, roundID(), 0, 0))
	e2ekit.Expect(t, r, 200, "")
	var none settled
	r.Into(t, &none)
	if none.Balance != signupBonus+6*credit || none.BetEntry != "" || none.WinEntry != "" {
		t.Fatalf("empty round %+v", none)
	}
	if _, total := ledger(t, p, ""); total != 2 {
		t.Fatalf("ledger total %d", total)
	}
}

// A round that moved no money is still recorded: a later retry with other
// amounts or another player is a conflict, not a second settlement.
func TestSettleEmptyRoundIsRecorded(t *testing.T) {
	s := newStage(t)
	p, other := s.player(t), s.player(t)
	round := roundID()
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, round, 0, 0)), 200, "")
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, round, 0, 0)), 200, "") // retry
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, round, 0, 500*credit)), 409, "Conflict")
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, round, credit, 0)), 409, "Conflict")
	e2ekit.Expect(t, s.settle(t, s.settleBody(other, round, 0, 0)), 409, "Conflict")
	if b := e2ekit.Balance(t, p); b != signupBonus {
		t.Fatalf("balance %d", b)
	}
	if _, total := ledger(t, p, ""); total != 1 {
		t.Fatalf("ledger total %d", total)
	}
}

// Two players racing on one round ID: exactly one settles it.
func TestSettleRoundRaceAcrossPlayers(t *testing.T) {
	s := newStage(t)
	players := []e2ekit.Player{s.player(t), s.player(t), s.player(t), s.player(t)}
	for _, p := range players {
		e2ekit.Balance(t, p) // create the wallets first, so only the round is contended
	}
	round := roundID()
	status := make([]int, len(players))
	var wg sync.WaitGroup
	for i, p := range players {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := s.settle(t, s.settleBody(p, round, credit, 3*credit))
			status[i] = r.Status
			if r.Status != 200 && r.Error.Code != "Conflict" {
				t.Errorf("player %d: %d %s", i, r.Status, r.Raw)
			}
		}()
	}
	wg.Wait()
	winners := 0
	for i, p := range players {
		want := int64(signupBonus)
		if status[i] == 200 {
			winners++
			want += 2 * credit
		}
		if b := e2ekit.Balance(t, p); b != want {
			t.Fatalf("player %d (status %d): balance %d, want %d", i, status[i], b, want)
		}
	}
	if winners != 1 {
		t.Fatalf("%d players settled the round, want 1 (%v)", winners, status)
	}
}

func TestSettleValidation(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	for name, b := range map[string]map[string]any{
		"negative bet": s.settleBody(p, roundID(), -credit, 0),
		"negative win": s.settleBody(p, roundID(), 0, -credit),
		"bad game":     {"user_id": p.ID, "game_code": "Bad Game", "round_id": roundID(), "bet": credit},
		"bad round":    {"user_id": p.ID, "game_code": s.game, "round_id": "a:b", "bet": credit},
		"no user":      {"game_code": s.game, "round_id": roundID(), "bet": credit},
		"numeric user": {"user_id": 1, "game_code": s.game, "round_id": roundID(), "bet": credit},
	} {
		if r := s.settle(t, b); r.Status != 400 {
			t.Errorf("%s: %d %s", name, r.Status, r.Raw)
		}
	}
}

func TestDeposit(t *testing.T) {
	p, other := e2ekit.NewPlayer(t, "platform"), e2ekit.NewPlayer(t, "platform")
	h := e2ekit.Internal(t)
	url := e2ekit.PlatformURL + "/internal/v1/wallets/" + p.ID + "/deposit"
	order := fmt.Sprintf("e2e-%d", time.Now().UnixNano())
	body := map[string]any{"order_id": order, "amount": 500 * credit, "remark": "top-up"}
	r := e2ekit.Call(t, "POST", url, body, h)
	e2ekit.Expect(t, r, 200, "")
	var first entry
	r.Into(t, &first)
	if first.Type != "deposit" || first.Amount != 500*credit || first.BalanceAfter != signupBonus+500*credit || first.RefType != "payment" || first.RefID != order {
		t.Fatalf("deposit %+v", first)
	}
	var again entry
	r = e2ekit.Call(t, "POST", url, body, h)
	e2ekit.Expect(t, r, 200, "")
	r.Into(t, &again)
	if again.ID != first.ID {
		t.Fatalf("retry wrote entry %s, first %s", again.ID, first.ID)
	}
	e2ekit.Expect(t, e2ekit.Call(t, "POST", url, map[string]any{"order_id": order, "amount": 400 * credit}, h), 409, "Conflict")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/internal/v1/wallets/"+other.ID+"/deposit", body, h), 409, "Conflict")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", url, map[string]any{"order_id": "bad id!", "amount": credit}, h), 400, "")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", url, map[string]any{"order_id": order + "x", "amount": 0}, h), 400, "")
	if b := e2ekit.Balance(t, p); b != signupBonus+500*credit {
		t.Fatalf("balance %d", b)
	}
}

func TestAdjust(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	h := e2ekit.Internal(t)
	url := e2ekit.PlatformURL + "/internal/v1/wallets/" + p.ID + "/adjust"
	key := fmt.Sprintf("e2e-adj-%d", time.Now().UnixNano())
	body := map[string]any{"kind": "correction", "amount": -300 * credit, "reason": "goodwill reversal", "idempotency_key": key, "operator": "e2e"}
	r := e2ekit.Call(t, "POST", url, body, h)
	e2ekit.Expect(t, r, 200, "")
	var e entry
	r.Into(t, &e)
	if e.Type != "admin_adjust" || e.Amount != -300*credit || e.BalanceAfter != signupBonus-300*credit {
		t.Fatalf("adjust %+v", e)
	}
	e2ekit.Expect(t, e2ekit.Call(t, "POST", url, body, h), 200, "") // retry
	body["amount"] = -200 * credit
	e2ekit.Expect(t, e2ekit.Call(t, "POST", url, body, h), 409, "Conflict")
	big := map[string]any{"kind": "correction", "amount": -signupBonus, "reason": "too much", "idempotency_key": key + "-big", "operator": "e2e"}
	e2ekit.Expect(t, e2ekit.Call(t, "POST", url, big, h), 409, "InsufficientBalance")
	if b := e2ekit.Balance(t, p); b != signupBonus-300*credit {
		t.Fatalf("balance %d", b)
	}

	// the internal ledger filters by player
	r = e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/internal/v1/ledger?type=admin_adjust&user_id="+p.ID, nil, h)
	e2ekit.Expect(t, r, 200, "")
	var list []entry
	r.Into(t, &list)
	if r.Page.Total != 1 || list[0].ID != e.ID {
		t.Fatalf("internal ledger %d %+v", r.Page.Total, list)
	}

	// a bonus is a credit of its own type; a kind is required
	gift := map[string]any{"kind": "bonus", "amount": 50 * credit, "reason": "welcome back", "idempotency_key": key + "-bonus", "operator": "e2e"}
	r = e2ekit.Call(t, "POST", url, gift, h)
	e2ekit.Expect(t, r, 200, "")
	r.Into(t, &e)
	if e.Type != "bonus" || e.Amount != 50*credit || e.BalanceAfter != signupBonus-250*credit {
		t.Fatalf("bonus %+v", e)
	}
	gift["amount"], gift["idempotency_key"] = -50*credit, key+"-bonusd"
	e2ekit.Expect(t, e2ekit.Call(t, "POST", url, gift, h), 400, "InvalidRequest")
	delete(gift, "kind")
	gift["amount"] = 50 * credit
	e2ekit.Expect(t, e2ekit.Call(t, "POST", url, gift, h), 400, "InvalidRequest")
	// the key of a correction cannot be reused for a bonus
	body["kind"], body["amount"] = "bonus", 300*credit
	e2ekit.Expect(t, e2ekit.Call(t, "POST", url, body, h), 409, "Conflict")
}

// TestWalletEvents needs NATS, which the stack does not expose:
//
//	task docker:forward
//	NATS_URL=nats://127.0.0.1:14222 task platform:e2e
func TestWalletEvents(t *testing.T) {
	s := newStage(t)
	natsURL := os.Getenv("NATS_URL")
	if natsURL == "" {
		t.Skip("NATS_URL not set (run task docker:forward)")
	}
	nc, err := nats.Connect(natsURL)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	ch := make(chan *nats.Msg, 64)
	if _, err := nc.ChanSubscribe("platform.wallet.changed", ch); err != nil {
		t.Fatal(err)
	}
	if err := nc.Flush(); err != nil {
		t.Fatal(err)
	}

	p := s.player(t)
	round := roundID()
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, round, 2*credit, 5*credit)), 200, "") // creates the wallet too

	want := map[string]int64{"signup_bonus": signupBonus, "bet": -2 * credit, "payout": 5 * credit}
	deadline := time.After(10 * time.Second)
	for len(want) > 0 {
		select {
		case m := <-ch:
			var ev struct {
				LedgerID     string `json:"ledger_id"`
				UserID       string `json:"user_id"`
				Type         string `json:"type"`
				Amount       int64  `json:"amount"`
				BalanceAfter int64  `json:"balance_after"`
				RefID        string `json:"ref_id"`
			}
			_ = json.Unmarshal(m.Data, &ev)
			if ev.UserID != p.ID {
				continue
			}
			if a, ok := want[ev.Type]; !ok || a != ev.Amount || ev.LedgerID == "" {
				t.Fatalf("event %s", m.Data)
			}
			if ev.Type != "signup_bonus" && ev.RefID != s.game+":"+round {
				t.Fatalf("event ref %s", m.Data)
			}
			delete(want, ev.Type)
		case <-deadline:
			t.Fatalf("events missing: %v", want)
		}
	}
}
