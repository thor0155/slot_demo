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
	"github.com/stretchr/testify/require"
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
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var l struct{ URL string }
	r.Into(t, &l)
	u, err := url.Parse(l.URL)
	require.NoError(t, err)
	r = e2ekit.Call(t, "POST", gameURL+"/api/game/v1/sessions", map[string]any{"launch_token": u.Query().Get("launch")}, nil)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var s struct{ Token string }
	r.Into(t, &s)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, wsURL, nil) //nolint:bodyclose // coder/websocket closes the handshake response
	require.NoError(t, err, "dial %s", wsURL)
	t.Cleanup(func() { _ = c.CloseNow() })
	hello, _ := msgpack.Marshal(map[string]any{"token": s.Token, "client_version": "e2e"})
	require.NoError(t, c.Write(ctx, websocket.MessageBinary, transport.EncodeFrame(transport.Message{Type: tHello, Payload: hello})))
	typ, _ := next(t, c)
	require.EqualValues(t, tWelcome, typ, "want welcome")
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
		require.NoError(t, err)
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
	require.EqualValues(t, tKicked, typ, "want kick")
	require.EqualValues(t, reason, k.Reason, "want kick")
	typ, _ = next(t, c)
	require.EqualValues(t, 0, typ, "the connection stays open")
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
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var list []onlineMember
	r.Into(t, &list)
	require.True(t, int64(len(list)) <= total(t, r), "more members than the count: %s", r.Raw)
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

	require.Contains(t, onlineIDs(t, viewer), p.ID, "not listed online")
	r := call(t, "GET", "/players/online?size=100", nil, viewer)
	var list []onlineMember
	r.Into(t, &list)
	for _, m := range list {
		if m.ID == p.ID {
			require.Equal(t, p.Email, m.Email, "online member")
		}
	}

	path := "/members/" + p.ID + "/kick"
	resp := call(t, "POST", path, map[string]any{"reason": "e2e"}, viewer)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
	resp = call(t, "POST", path, map[string]any{}, operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = call(t, "POST", "/members/999999999999/kick", map[string]any{"reason": "e2e"}, operator)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)

	r = call(t, "POST", path, map[string]any{"reason": "abuse"}, operator)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	n, _ := r.Map(t)["sessions"].(float64)
	require.True(t, n >= 1, "kick: %s", r.Raw)
	expectKicked(t, c, "admin")
	logs := auditsOf(t, "member.kick", "member", p.ID)
	require.Len(t, logs, 1, "member.kick audit")
	require.EqualValues(t, operator.ID, logs[0].AdminID, "member.kick audit")
	require.Equal(t, "abuse", logs[0].Reason, "member.kick audit")

	// the session leaves the online list once game has closed it
	for deadline := time.Now().Add(5 * time.Second); slices.Contains(onlineIDs(t, viewer), p.ID); {
		require.False(t, time.Now().After(deadline), "still listed online after the kick")
		time.Sleep(100 * time.Millisecond)
	}
	// kicking a member who is not playing ends nothing, and still says so
	r = call(t, "POST", path, map[string]any{"reason": "again"}, operator)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	n, _ = r.Map(t)["sessions"].(float64)
	require.EqualValues(t, 0, n, "second kick: %s", r.Raw)
}

// A ban ends the player's game session too, not only their tokens.
func TestBanKicks(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-bankick")
	operator := signedIn(t, "operator")
	c := playing(t, p)
	resp := sensitive(t, "PUT", "/members/"+p.ID+"/status", map[string]any{"status": "banned", "reason": "e2e"}, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	expectKicked(t, c, "banned")
}
