//go:build e2e

package e2e

import (
	"context"
	"net/url"
	"slices"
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

// Game's message types (game/internal/protocol).
const (
	tHello   = 1
	tWelcome = 2
	tKicked  = 30
)

// playing launches cosmic-cascade for the player and signs in on game's
// WebSocket, as the client does.
func playing(t *testing.T, p e2ekit.Player) *websocket.Conn {
	t.Helper()
	r := e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/api/platform/v1/games/cosmic-cascade/launch", map[string]any{"lang": "en"}, e2ekit.Bearer(p.Access))
	e2ekit.Expect(t, r, 200, "")
	var l struct{ URL string }
	r.Into(t, &l)
	u, err := url.Parse(l.URL)
	if err != nil {
		t.Fatal(err)
	}
	r = e2ekit.Call(t, "POST", gameURL+"/api/game/v1/sessions", map[string]any{"launch_token": u.Query().Get("launch")}, nil)
	e2ekit.Expect(t, r, 200, "")
	var s struct{ Token string }
	r.Into(t, &s)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", wsURL, err)
	}
	t.Cleanup(func() { c.CloseNow() })
	hello, _ := msgpack.Marshal(map[string]any{"token": s.Token, "client_version": "e2e"})
	if err := c.Write(ctx, websocket.MessageBinary, transport.EncodeFrame(transport.Message{Type: tHello, Payload: hello})); err != nil {
		t.Fatal(err)
	}
	if typ, _ := next(t, c); typ != tWelcome {
		t.Fatalf("want welcome, got %d", typ)
	}
	return c
}

// next reads the next message other than a balance update; a closed
// connection is type 0.
func next(t *testing.T, c *websocket.Conn) (byte, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for {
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
		if f.Type != 20 { // balance update
			return f.Type, f.Payload
		}
	}
}

// expectKicked waits for game's kick notice and the end of the connection.
func expectKicked(t *testing.T, c *websocket.Conn, reason string) {
	t.Helper()
	typ, payload := next(t, c)
	var k struct {
		Reason string `msgpack:"reason"`
	}
	_ = msgpack.Unmarshal(payload, &k)
	if typ != tKicked || k.Reason != reason {
		t.Fatalf("want kick %q, got type %d %+v", reason, typ, k)
	}
	if typ, _ := next(t, c); typ != 0 {
		t.Fatalf("the connection stays open: %d", typ)
	}
	c.Close(websocket.StatusNormalClosure, "") // as the client does
}

type onlineMember struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

// onlineIDs is every member admin lists as online.
func onlineIDs(t *testing.T, a *Admin) []string {
	t.Helper()
	r := call(t, "GET", "/players/online?size=100", nil, a)
	e2ekit.Expect(t, r, 200, "")
	var list []onlineMember
	r.Into(t, &list)
	if int64(len(list)) > total(t, r) {
		t.Fatalf("more members than the count: %s", r.Raw)
	}
	ids := make([]string, len(list))
	for i, m := range list {
		ids[i] = m.ID
	}
	return ids
}

func TestOnlineAndKick(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-kick")
	viewer, operator := signedIn(t, "viewer"), signedIn(t, "operator")
	c := playing(t, p)

	if ids := onlineIDs(t, viewer); !slices.Contains(ids, p.ID) {
		t.Fatalf("%s is not listed online: %v", p.ID, ids)
	}
	r := call(t, "GET", "/players/online?size=100", nil, viewer)
	var list []onlineMember
	r.Into(t, &list)
	for _, m := range list {
		if m.ID == p.ID && m.Email != p.Email {
			t.Fatalf("online member: %+v", m)
		}
	}

	path := "/members/" + p.ID + "/kick"
	e2ekit.Expect(t, call(t, "POST", path, map[string]any{"reason": "e2e"}, viewer), 403, "Forbidden")
	e2ekit.Expect(t, call(t, "POST", path, map[string]any{}, operator), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "POST", "/members/999999999999/kick", map[string]any{"reason": "e2e"}, operator), 404, "")

	r = call(t, "POST", path, map[string]any{"reason": "abuse"}, operator)
	e2ekit.Expect(t, r, 200, "")
	if n, _ := r.Map(t)["sessions"].(float64); n < 1 {
		t.Fatalf("kick: %s", r.Raw)
	}
	expectKicked(t, c, "admin")
	if logs := auditsOf(t, "member.kick", "member", p.ID); len(logs) != 1 || logs[0].AdminID != operator.ID || logs[0].Reason != "abuse" {
		t.Fatalf("member.kick audit: %+v", logs)
	}

	// the session leaves the online list once game has closed it
	for deadline := time.Now().Add(5 * time.Second); slices.Contains(onlineIDs(t, viewer), p.ID); {
		if time.Now().After(deadline) {
			t.Fatal("still listed online after the kick")
		}
		time.Sleep(100 * time.Millisecond)
	}
	// kicking a member who is not playing ends nothing, and still says so
	r = call(t, "POST", path, map[string]any{"reason": "again"}, operator)
	e2ekit.Expect(t, r, 200, "")
	if n, _ := r.Map(t)["sessions"].(float64); n != 0 {
		t.Fatalf("second kick: %s", r.Raw)
	}
}

// A ban ends the player's game session too, not only their tokens.
func TestBanKicks(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-bankick")
	operator := signedIn(t, "operator")
	c := playing(t, p)
	e2ekit.Expect(t, call(t, "PUT", "/members/"+p.ID+"/status", map[string]any{"status": "banned", "reason": "e2e"}, operator), 200, "")
	expectKicked(t, c, "banned")
}
