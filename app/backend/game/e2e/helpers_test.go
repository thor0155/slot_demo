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
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/thor0155/go-framework/realtime/transport"
	"github.com/vmihailenco/msgpack/v5"
)

var (
	authURL     = env("AUTH_URL", "http://localhost:8081")
	gameURL     = env("GAME_URL", "http://localhost:8082")
	platformURL = env("PLATFORM_URL", "http://localhost:8087") // owns the wallets
	wsURL       = env("GAME_WS_URL", "ws://localhost:8083/ws")
	mailpitURL  = env("MAILPIT_URL", "http://127.0.0.1:8025")
	secretsDir  = env("SECRETS_DIR", "../../../../.secrets") // relative to game/e2e
	httpClient  = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	codeRe = regexp.MustCompile(`\b(\d{6})\b`)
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

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func secret(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(secretsDir, name))
	if err != nil {
		t.Fatalf("read secret %s: %v", name, err)
	}
	return strings.TrimSpace(string(b))
}

// ------------------------------------------------------------------ HTTP

type resp struct {
	Status int
	Data   json.RawMessage
	Error  struct {
		Code string `json:"code"`
	}
	Page struct {
		Total int64 `json:"total"`
	}
	raw []byte
}

func (r resp) into(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.Data, v); err != nil {
		t.Fatalf("decode %s: %v", r.raw, err)
	}
}

func call(t *testing.T, method, url string, body any, headers map[string]string) resp {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, rd)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer res.Body.Close()
	out := resp{Status: res.StatusCode}
	out.raw, _ = io.ReadAll(res.Body)
	var env struct {
		Data  json.RawMessage `json:"data"`
		Error json.RawMessage `json:"error"`
		Page  json.RawMessage `json:"page"`
	}
	_ = json.Unmarshal(out.raw, &env)
	out.Data = env.Data
	_ = json.Unmarshal(env.Error, &out.Error)
	_ = json.Unmarshal(env.Page, &out.Page)
	return out
}

func expect(t *testing.T, r resp, status int, code string) {
	t.Helper()
	if r.Status != status || (code != "" && r.Error.Code != code) {
		t.Fatalf("want %d %s, got %d %s", status, code, r.Status, r.raw)
	}
}

func bearer(tok string) map[string]string { return map[string]string{"Authorization": "Bearer " + tok} }

func internal(t *testing.T) map[string]string {
	return map[string]string{"X-Internal-Token": secret(t, "internal.token")}
}

// ------------------------------------------------------------------ players

type player struct {
	ID     string
	Access string
}

// newPlayer registers and verifies a player through auth and Mailpit.
func newPlayer(t *testing.T) player {
	t.Helper()
	email := fmt.Sprintf("e2e-game-%d@example.test", time.Now().UnixNano())
	pw := "Passw0rd!"
	expect(t, call(t, "POST", authURL+"/api/auth/v1/register", map[string]any{"email": email, "password": pw, "nickname": "Gamer"}, nil), 202, "")
	code := mailCode(t, email)
	r := call(t, "POST", authURL+"/api/auth/v1/register/verify", map[string]any{"email": email, "password": pw, "code": code}, nil)
	expect(t, r, 200, "")
	var tokens struct {
		AccessToken string `json:"access_token"`
	}
	r.into(t, &tokens)
	me := call(t, "GET", authURL+"/api/auth/v1/me", nil, bearer(tokens.AccessToken))
	var u struct{ ID string }
	me.into(t, &u)
	return player{ID: u.ID, Access: tokens.AccessToken}
}

func mailCode(t *testing.T, to string) string {
	t.Helper()
	q := url.QueryEscape(fmt.Sprintf(`to:"%s"`, to))
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		res, err := httpClient.Get(mailpitURL + "/api/v1/search?query=" + q)
		if err == nil {
			var list struct {
				Messages []struct {
					ID string `json:"ID"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(res.Body).Decode(&list)
			res.Body.Close()
			if len(list.Messages) > 0 {
				r2, err := httpClient.Get(mailpitURL + "/api/v1/message/" + list.Messages[0].ID)
				if err == nil {
					var msg struct{ Text string }
					_ = json.NewDecoder(r2.Body).Decode(&msg)
					r2.Body.Close()
					if c := codeRe.FindString(msg.Text); c != "" {
						return c
					}
				}
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("no verification mail for %s", to)
	return ""
}

// balance reads the player's wallet from platform, which owns the wallets.
func balance(t *testing.T, p player) int64 {
	t.Helper()
	r := call(t, "GET", platformURL+"/api/platform/v1/wallet", nil, bearer(p.Access))
	expect(t, r, 200, "")
	var w struct{ Balance int64 }
	r.into(t, &w)
	return w.Balance
}

type ledgerEntry struct {
	ID           string
	Type         string
	Amount       int64
	BalanceAfter int64  `json:"balance_after"`
	RefType      string `json:"ref_type"`
	RefID        string `json:"ref_id"`
}

// ledger lists the player's platform ledger, newest first.
func ledger(t *testing.T, p player, query string) []ledgerEntry {
	t.Helper()
	r := call(t, "GET", platformURL+"/api/platform/v1/wallet/ledger?"+query, nil, bearer(p.Access))
	expect(t, r, 200, "")
	var list []ledgerEntry
	r.into(t, &list)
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

// login opens a connection and completes the Hello handshake.
func login(t *testing.T, p player) (*wsConn, welcome) {
	t.Helper()
	w := dial(t)
	w.send(tHello, map[string]any{"token": p.Access, "client_version": "e2e"})
	var wel welcome
	w.expectMsg(tWelcome, &wel)
	return w, wel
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
