//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

	"github.com/coder/websocket"
	"github.com/thor0155/go-framework/realtime/transport"
	"github.com/vmihailenco/msgpack/v5"
)

var adminWSURL = e2ekit.Env("ADMIN_WS_URL", "ws://localhost:8085/ws")

// admin's dashboard message types (admin/internal/protocol).
const (
	dHello     = 1
	dWelcome   = 2
	dTick      = 40
	dRoundFeed = 41
	dBigWin    = 42
	dError     = 99
)

type feedRound struct {
	GameCode string  `json:"game_code" msgpack:"game_code"`
	RoundID  string  `json:"round_id" msgpack:"round_id"`
	UserID   string  `json:"user_id" msgpack:"user_id"`
	Nickname string  `json:"nickname" msgpack:"nickname"`
	Bet      int64   `json:"bet" msgpack:"bet"`
	Win      int64   `json:"win" msgpack:"win"`
	Multiple float64 `json:"multiple" msgpack:"multiple"`
	Big      bool    `json:"big" msgpack:"big"`
}

// dashboard opens the dashboard's WebSocket and says Hello with token.
func dashboard(t *testing.T, token string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, adminWSURL, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", adminWSURL, err)
	}
	t.Cleanup(func() { c.CloseNow() })
	hello, _ := msgpack.Marshal(map[string]any{"token": token})
	if err := c.Write(ctx, websocket.MessageBinary, transport.EncodeFrame(transport.Message{Type: dHello, Payload: hello})); err != nil {
		t.Fatal(err)
	}
	return c
}

// read returns the next message within d; a closed connection is type 0.
func read(t *testing.T, c *websocket.Conn, d time.Duration) (byte, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	_, data, err := c.Read(ctx)
	if err != nil {
		return 0, nil
	}
	f, err := transport.DecodeFrame(data, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if transport.IsControl(f) {
		return 0, nil
	}
	return f.Type, f.Payload
}

// settledRound plays one round of a test provider's game for a new player:
// the bet and win settled through platform's provider API.
func settledRound(t *testing.T, bet, win int64) (round string, player e2ekit.Player) {
	t.Helper()
	p := e2ekit.NewProvider(t)
	game := p.AddGame(t, "http://localhost:5173/")
	player = e2ekit.NewPlayer(t, "adm-dash")
	p.Launch(t, player, game)
	round = fmt.Sprintf("dash-%d", time.Now().UnixNano())
	e2ekit.Expect(t, p.Call(t, "POST", "/rounds/settle", map[string]any{"user_id": player.ID, "game_code": game,
		"round_id": round, "bet": bet, "win": win}), 200, "")
	return round, player
}

func TestDashboardLive(t *testing.T) {
	viewer := signedIn(t, "viewer")
	c := dashboard(t, viewer.Access)
	if typ, _ := read(t, c, 5*time.Second); typ != dWelcome {
		t.Fatalf("want Welcome, got %d", typ)
	}
	round, player := settledRound(t, 100, 6000)

	var ticks int
	var fed, big bool
	deadline := time.Now().Add(20 * time.Second)
	for !(fed && big && ticks > 0) && time.Now().Before(deadline) {
		typ, payload := read(t, c, 5*time.Second)
		switch typ {
		case 0:
			t.Fatal("dashboard closed")
		case dTick:
			var d struct {
				Online  int `msgpack:"online"`
				Minutes []struct {
					Rounds int64 `msgpack:"rounds"`
				} `msgpack:"minutes"`
			}
			if err := msgpack.Unmarshal(payload, &d); err != nil || len(d.Minutes) != 60 {
				t.Fatalf("tick: %+v %v", d, err)
			}
			ticks++
		case dRoundFeed, dBigWin:
			var r feedRound
			if err := msgpack.Unmarshal(payload, &r); err != nil {
				t.Fatal(err)
			}
			if r.RoundID != round {
				continue // another test's, or a game's
			}
			if r.UserID != player.ID || r.Bet != 100 || r.Win != 6000 || r.Multiple != 60 || !r.Big || r.Nickname == "" {
				t.Fatalf("round pushed: %+v", r)
			}
			if typ == dRoundFeed {
				fed = true
			} else {
				big = true
			}
		}
	}
	if !fed || !big || ticks == 0 {
		t.Fatalf("pushed: round %v, big win %v, ticks %d", fed, big, ticks)
	}

	// what the dashboard reads when it opens
	r := call(t, "GET", "/dashboard/feed", nil, viewer)
	e2ekit.Expect(t, r, 200, "")
	var f struct {
		Rounds  []feedRound `json:"rounds"`
		BigWins []feedRound `json:"big_wins"`
	}
	r.Into(t, &f)
	in := func(list []feedRound) int {
		n := 0
		for _, x := range list {
			if x.RoundID == round {
				n++
			}
		}
		return n
	}
	if in(f.Rounds) != 1 || in(f.BigWins) != 1 {
		t.Fatalf("feed: the round %d times, big wins %d times", in(f.Rounds), in(f.BigWins))
	}
	r = call(t, "GET", "/dashboard/summary", nil, viewer)
	e2ekit.Expect(t, r, 200, "")
	var d struct {
		Online int `json:"online"`
		Today  struct {
			Bet, Win, Rounds, Players int64
			Date                      string
		} `json:"today"`
		Minutes []struct{ Rounds int64 } `json:"minutes"`
	}
	r.Into(t, &d)
	if d.Today.Bet < 100 || d.Today.Win < 6000 || d.Today.Rounds < 1 || d.Today.Players < 1 || len(d.Minutes) != 60 ||
		d.Minutes[59].Rounds+d.Minutes[58].Rounds < 1 || d.Online < 0 {
		t.Fatalf("summary: %+v", d)
	}
}

func TestDashboardRefusesABadToken(t *testing.T) {
	c := dashboard(t, "not-a-token")
	typ, payload := read(t, c, 5*time.Second)
	var e struct {
		Code string `msgpack:"code"`
	}
	_ = msgpack.Unmarshal(payload, &e)
	if typ != dError || e.Code != "InvalidToken" {
		t.Fatalf("want Error InvalidToken, got %d %+v", typ, e)
	}
	if typ, _ := read(t, c, 5*time.Second); typ != 0 {
		t.Fatalf("connection still open (%d)", typ)
	}
	// the API refuses it too
	e2ekit.Expect(t, call(t, "GET", "/dashboard/summary", nil, &Admin{Access: "not-a-token"}), 401, "")
}

// An open dashboard outlives its access token: an admin disabled since is
// signed out of it at the next check.
func TestDashboardClosesForADisabledAdmin(t *testing.T) {
	viewer := signedIn(t, "viewer")
	c := dashboard(t, viewer.Access)
	if typ, _ := read(t, c, 5*time.Second); typ != dWelcome {
		t.Fatalf("want Welcome, got %d", typ)
	}
	e2ekit.Expect(t, call(t, "PUT", "/admins/"+viewer.ID, map[string]any{"status": "disabled", "reason": "e2e"},
		superAdmin(t)), 200, "")
	expectDashboardEnded(t, c)
}

// expectDashboardEnded waits for the dashboard to send InvalidToken and
// close: the admin is checked again every 15 seconds.
func expectDashboardEnded(t *testing.T, c *websocket.Conn) {
	t.Helper()
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		typ, payload := read(t, c, 5*time.Second)
		if typ == dError {
			var e struct {
				Code string `msgpack:"code"`
			}
			_ = msgpack.Unmarshal(payload, &e)
			if e.Code != "InvalidToken" {
				t.Fatalf("error %+v", e)
			}
			if typ, _ := read(t, c, 5*time.Second); typ != 0 {
				t.Fatalf("connection still open (%d)", typ)
			}
			return
		}
		if typ == 0 {
			t.Fatal("closed without an error")
		}
	}
	t.Fatal("dashboard still open")
}

// A round played with debit, credit and rollback calls is counted when its
// final credit closes it, with its net bet: the rolled back debit is not one.
func TestDashboardCountsARoundOfCalls(t *testing.T) {
	viewer := signedIn(t, "viewer")
	p := e2ekit.NewProvider(t)
	game := p.AddGame(t, "http://localhost:5173/")
	player := e2ekit.NewPlayer(t, "adm-dash")
	p.Launch(t, player, game)
	round := fmt.Sprintf("dash-tx-%d", time.Now().UnixNano())
	tx := func(id string, extra map[string]any) map[string]any {
		m := map[string]any{"user_id": player.ID, "game_code": game, "round_id": round, "tx_id": round + id}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	e2ekit.Expect(t, p.Call(t, "POST", "/rounds/debit", tx("-d1", map[string]any{"amount": 100})), 200, "")
	e2ekit.Expect(t, p.Call(t, "POST", "/rounds/debit", tx("-d2", map[string]any{"amount": 50})), 200, "")
	e2ekit.Expect(t, p.Call(t, "POST", "/rounds/rollback", tx("-rb", map[string]any{"ref_tx_id": round + "-d2"})), 200, "")
	e2ekit.Expect(t, p.Call(t, "POST", "/rounds/credit", tx("-c1", map[string]any{"amount": 30})), 200, "")

	find := func() *feedRound {
		r := call(t, "GET", "/dashboard/feed", nil, viewer)
		e2ekit.Expect(t, r, 200, "")
		var f struct {
			Rounds []feedRound `json:"rounds"`
		}
		r.Into(t, &f)
		for _, x := range f.Rounds {
			if x.RoundID == round && x.GameCode == game {
				return &x
			}
		}
		return nil
	}
	time.Sleep(2 * time.Second) // the outbox publishes within a second
	if find() != nil {
		t.Fatal("an open round was counted")
	}
	e2ekit.Expect(t, p.Call(t, "POST", "/rounds/credit", tx("-c2", map[string]any{"amount": 20, "final": true})), 200, "")
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if x := find(); x != nil {
			if x.Bet != 100 || x.Win != 50 || x.Multiple != 0.5 || x.Big {
				t.Fatalf("round counted: %+v", x)
			}
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("the closed round was not counted")
}
