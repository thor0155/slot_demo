//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
	c, _, err := websocket.Dial(ctx, adminWSURL, nil) //nolint:bodyclose // coder/websocket closes the handshake response
	require.NoError(t, err, "dial %s", adminWSURL)
	t.Cleanup(func() { _ = c.CloseNow() })
	hello, _ := msgpack.Marshal(map[string]any{"token": token})
	require.NoError(t, c.Write(ctx, websocket.MessageBinary, transport.EncodeFrame(transport.Message{Type: dHello, Payload: hello})))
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
	require.NoError(t, err)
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
	resp := p.Call(t, "POST", "/rounds/settle", map[string]any{"user_id": player.ID, "game_code": game,
		"round_id": round, "bet": bet, "win": win})
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	return round, player
}

func TestDashboardLive(t *testing.T) {
	viewer := signedIn(t, "viewer")
	c := dashboard(t, viewer.Access)
	typ, _ := read(t, c, 5*time.Second)
	require.EqualValues(t, dWelcome, typ, "want Welcome")
	round, player := settledRound(t, 100, 6000)

	var ticks int
	var fed, big bool
	deadline := time.Now().Add(20 * time.Second)
	for (!fed || !big || ticks == 0) && time.Now().Before(deadline) {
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
			require.NoError(t, msgpack.Unmarshal(payload, &d), "tick")
			require.Len(t, d.Minutes, 60, "tick")
			ticks++
		case dRoundFeed, dBigWin:
			var r feedRound
			require.NoError(t, msgpack.Unmarshal(payload, &r))
			if r.RoundID != round {
				continue // another test's, or a game's
			}
			require.EqualValues(t, player.ID, r.UserID, "round pushed")
			require.EqualValues(t, 100, r.Bet, "round pushed")
			require.EqualValues(t, 6000, r.Win, "round pushed")
			require.EqualValues(t, 60, r.Multiple, "round pushed")
			require.True(t, r.Big, "round pushed: %+v", r)
			require.NotEmpty(t, r.Nickname, "round pushed: %+v", r)
			if typ == dRoundFeed {
				fed = true
			} else {
				big = true
			}
		}
	}
	require.True(t, fed, "pushed: round %v, big win %v, ticks %d", fed, big, ticks)
	require.True(t, big, "pushed: round %v, big win %v, ticks %d", fed, big, ticks)
	require.NotEqual(t, 0, ticks, "pushed: round")

	// what the dashboard reads when it opens
	r := call(t, "GET", "/dashboard/feed", nil, viewer)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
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
	require.EqualValues(t, 1, in(f.Rounds), "feed: the round")
	require.EqualValues(t, 1, in(f.BigWins), "feed: the round")
	r = call(t, "GET", "/dashboard/summary", nil, viewer)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var d struct {
		Online int `json:"online"`
		Today  struct {
			Bet, Win, Rounds, Players int64
			Date                      string
		} `json:"today"`
		Minutes []struct{ Rounds int64 } `json:"minutes"`
	}
	r.Into(t, &d)
	require.True(t, d.Today.Bet >= 100, "summary: %+v", d)
	require.True(t, d.Today.Win >= 6000, "summary: %+v", d)
	require.True(t, d.Today.Rounds >= 1, "summary: %+v", d)
	require.True(t, d.Today.Players >= 1, "summary: %+v", d)
	require.Len(t, d.Minutes, 60, "summary")
	require.True(t, d.Minutes[59].Rounds+d.Minutes[58].Rounds >= 1, "summary: %+v", d)
	require.True(t, d.Online >= 0, "summary: %+v", d)
}

func TestDashboardRefusesABadToken(t *testing.T) {
	c := dashboard(t, "not-a-token")
	typ, payload := read(t, c, 5*time.Second)
	var e struct {
		Code string `msgpack:"code"`
	}
	_ = msgpack.Unmarshal(payload, &e)
	require.EqualValues(t, dError, typ, "want Error InvalidToken")
	require.Equal(t, "InvalidToken", e.Code, "want Error InvalidToken")
	typ, _ = read(t, c, 5*time.Second)
	require.EqualValues(t, 0, typ, "connection still open")
	// the API refuses it too
	resp := call(t, "GET", "/dashboard/summary", nil, &Admin{Access: "not-a-token"})
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
}

// An open dashboard outlives its access token: an admin disabled since is
// signed out of it at the next check.
func TestDashboardClosesForADisabledAdmin(t *testing.T) {
	viewer := signedIn(t, "viewer")
	c := dashboard(t, viewer.Access)
	typ, _ := read(t, c, 5*time.Second)
	require.EqualValues(t, dWelcome, typ, "want Welcome")
	resp := sensitive(t, "PUT", "/admins/"+viewer.ID, map[string]any{"status": "disabled", "reason": "e2e"},
		superAdmin(t))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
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
			require.Equal(t, "InvalidToken", e.Code, "error")
			typ, _ := read(t, c, 5*time.Second)
			require.EqualValues(t, 0, typ, "connection still open")
			return
		}
		require.NotEqualValues(t, 0, typ, "closed without an error")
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
	resp := p.Call(t, "POST", "/rounds/debit", tx("-d1", map[string]any{"amount": 100}))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = p.Call(t, "POST", "/rounds/debit", tx("-d2", map[string]any{"amount": 50}))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = p.Call(t, "POST", "/rounds/rollback", tx("-rb", map[string]any{"ref_tx_id": round + "-d2"}))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = p.Call(t, "POST", "/rounds/credit", tx("-c1", map[string]any{"amount": 30}))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)

	find := func() *feedRound {
		r := call(t, "GET", "/dashboard/feed", nil, viewer)
		require.Equal(t, 200, r.Status, "%s", r.Raw)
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
	require.Nil(t, find(), "an open round was counted")
	resp = p.Call(t, "POST", "/rounds/credit", tx("-c2", map[string]any{"amount": 20, "final": true}))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	// find calls require, which must run on the test's goroutine: no Eventually
	deadline := time.Now().Add(10 * time.Second)
	x := find()
	for ; x == nil; x = find() {
		require.True(t, time.Now().Before(deadline), "the closed round was not counted")
		time.Sleep(200 * time.Millisecond)
	}
	assert.EqualValues(t, 100, x.Bet, "round counted")
	assert.EqualValues(t, 50, x.Win, "round counted")
	assert.EqualValues(t, 0.5, x.Multiple, "round counted")
	assert.False(t, x.Big, "round counted: %+v", x)
}
