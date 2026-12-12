//go:build e2e

// End-to-end tests of the game service against a running stack
// (task docker:up):
//
//	task game:e2e
//
// AUTH_URL (http://localhost:8081), GAME_URL (http://localhost:8082),
// PLATFORM_URL (http://localhost:8087), GAME_WS_URL (ws://localhost:8083/ws), MAILPIT_URL (http://127.0.0.1:8025)
// and SECRETS_DIR (<repo>/.secrets) can be overridden.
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

var (
	gameURL = e2ekit.Env("GAME_URL", "http://localhost:8082")
	wsURL   = e2ekit.Env("GAME_WS_URL", "ws://localhost:8083/ws")
)

// Message types (internal/protocol).
const (
	tHello         = 1
	tWelcome       = 2
	tPing          = 3
	tPong          = 4
	tSpinRequest   = 10
	tSpinResult    = 11
	tBalanceUpdate = 20
	tKicked        = 30
	tError         = 99
)

const game = "cosmic-cascade"

// ------------------------------------------------------------------ wallet

type ledgerEntry struct {
	ID           string
	Type         string
	Amount       int64
	BalanceAfter int64  `json:"balance_after"`
	RefType      string `json:"ref_type"`
	RefID        string `json:"ref_id"`
}

// ledger lists the player's platform ledger, newest first.
func ledger(t *testing.T, p e2ekit.Player, query string) []ledgerEntry {
	t.Helper()
	r := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/wallet/ledger?"+query, nil, e2ekit.Bearer(p.Access))
	e2ekit.Expect(t, r, 200, "")
	var list []ledgerEntry
	r.Into(t, &list)
	return list
}

// ------------------------------------------------------------------ WebSocket

type wsConn struct {
	t *testing.T
	c *websocket.Conn
}

type message struct {
	Type    byte
	Payload []byte
	// set for the server's close notice
	Closed      bool
	CloseReason string
}

func dial(t *testing.T) *wsConn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", wsURL, err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return &wsConn{t: t, c: c}
}

func (w *wsConn) send(typ byte, payload any) {
	w.t.Helper()
	var b []byte
	if payload != nil {
		var err error
		if b, err = msgpack.Marshal(payload); err != nil {
			w.t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := w.c.Write(ctx, websocket.MessageBinary, transport.EncodeFrame(transport.Message{Type: typ, Payload: b})); err != nil {
		w.t.Fatalf("write: %v", err)
	}
}

func (w *wsConn) read() message {
	w.t.Helper()
	m, _ := w.readWithin(10 * time.Second)
	return m
}

// readWithin reads one message, giving up after d (timedOut). A timed-out
// read closes the connection (coder/websocket), so it must be the last read.
func (w *wsConn) readWithin(d time.Duration) (m message, timedOut bool) {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	_, data, err := w.c.Read(ctx)
	if err != nil {
		return message{Closed: true, CloseReason: err.Error()}, ctx.Err() != nil
	}
	f, err := transport.DecodeFrame(data, 1<<20)
	if err != nil {
		w.t.Fatalf("decode frame: %v", err)
	}
	if transport.IsControl(f) {
		_, reason, _ := transport.DecodeCloseNotice(f)
		return message{Closed: true, CloseReason: reason}, false
	}
	return message{Type: f.Type, Payload: f.Payload}, false
}

// expectNoMsg fails if any message arrives within d. It ends the connection,
// so call it last.
func (w *wsConn) expectNoMsg(d time.Duration) {
	w.t.Helper()
	m, timedOut := w.readWithin(d)
	if timedOut {
		return
	}
	if m.Closed {
		w.t.Fatalf("want no message, connection closed: %s", m.CloseReason)
	}
	w.t.Fatalf("want no message, got type %d", m.Type)
}

// expectMsg reads until a message of type typ arrives (skipping balance
// pushes unless asked for) and decodes it into v.
func (w *wsConn) expectMsg(typ byte, v any) {
	w.t.Helper()
	for {
		m := w.read()
		if m.Closed {
			w.t.Fatalf("want message %d, connection closed: %s", typ, m.CloseReason)
		}
		if m.Type == tBalanceUpdate && typ != tBalanceUpdate {
			continue
		}
		if m.Type != typ {
			var e wsError
			_ = msgpack.Unmarshal(m.Payload, &e)
			w.t.Fatalf("want message %d, got %d %+v", typ, m.Type, e)
		}
		if v != nil {
			if err := msgpack.Unmarshal(m.Payload, v); err != nil {
				w.t.Fatalf("decode %d: %v", typ, err)
			}
		}
		return
	}
}

type welcome struct {
	UserID     string `msgpack:"user_id"`
	Balance    int64  `msgpack:"balance"`
	GamesState []struct {
		GameCode      string `msgpack:"game_code"`
		FreeSpinsLeft int    `msgpack:"free_spins_left"`
	} `msgpack:"games_state"`
}

type wsError struct {
	Code    string `msgpack:"code"`
	Message string `msgpack:"message"`
	ReqID   string `msgpack:"req_id"`
}

type spinResult struct {
	ReqID      string `msgpack:"req_id"`
	RoundID    string `msgpack:"round_id"`
	Bet        int64  `msgpack:"bet"`
	IsFreeSpin bool   `msgpack:"is_free_spin"`
	Grid       []int  `msgpack:"grid"`
	Cascades   []struct {
		Wins []struct {
			Symbol int   `msgpack:"symbol"`
			Count  int   `msgpack:"count"`
			Amount int64 `msgpack:"amount"`
		} `msgpack:"wins"`
		GridAfter []int `msgpack:"grid_after"`
	} `msgpack:"cascades"`
	TotalWin int64 `msgpack:"total_win"`
	Balance  int64 `msgpack:"balance"`
	FreeSpin *struct {
		Left int `msgpack:"left"`
	} `msgpack:"free_spin"`
}

// login launches the game for the player, as the platform site does, opens a
// connection and completes the Hello handshake with the game session token.
func login(t *testing.T, p e2ekit.Player) (*wsConn, welcome) {
	t.Helper()
	return loginWith(t, token(t, p))
}

// token is a game session token for the player, from a platform launch.
func token(t *testing.T, p e2ekit.Player) string {
	t.Helper()
	return sessionFor(t, p).Token
}

func (w *wsConn) spin(reqID string, bet int64) message {
	w.t.Helper()
	w.send(tSpinRequest, map[string]any{"req_id": reqID, "game_code": game, "bet": bet})
	for {
		m := w.read()
		if m.Closed || (m.Type != tBalanceUpdate) {
			return m
		}
	}
}

func decode[T any](t *testing.T, m message) T {
	t.Helper()
	var v T
	if err := msgpack.Unmarshal(m.Payload, &v); err != nil {
		t.Fatalf("decode type %d: %v", m.Type, err)
	}
	return v
}

func reqID() string { return fmt.Sprintf("e2e-%d", time.Now().UnixNano()) }
