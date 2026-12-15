//go:build e2e

package e2e

import (
	"net/url"
	"testing"

	"slotdemo/pkg/e2ekit"

	"github.com/stretchr/testify/require"
)

type gameSession struct {
	Token     string `json:"token"`
	TokenType string `json:"token_type"`
	ExpiresIn int    `json:"expires_in"`
	UserID    string `json:"user_id"`
	GameCode  string `json:"game_code"`
	Lang      string `json:"lang"`
}

// launch asks platform for a launch URL, as the platform site does, and
// returns its one-time token.
func launch(t *testing.T, p e2ekit.Player, lang string) string {
	t.Helper()
	r := e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/api/platform/v1/games/"+game+"/launch", map[string]any{"lang": lang}, e2ekit.Bearer(p.Access))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var v struct{ URL string }
	r.Into(t, &v)
	u, err := url.Parse(v.URL)
	require.NoError(t, err)
	return u.Query().Get("launch")
}

func startSession(t *testing.T, launchToken string) e2ekit.Resp {
	t.Helper()
	return e2ekit.Call(t, "POST", gameURL+"/api/game/v1/sessions", map[string]any{"launch_token": launchToken}, nil)
}

// sessionFor launches the game for the player and starts a game session.
func sessionFor(t *testing.T, p e2ekit.Player) gameSession {
	t.Helper()
	r := startSession(t, launch(t, p, "zh-TW"))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var s gameSession
	r.Into(t, &s)
	return s
}

func loginWith(t *testing.T, token string) (*wsConn, welcome) {
	t.Helper()
	w := dial(t)
	w.send(tHello, map[string]any{"token": token, "client_version": "e2e"})
	var wel welcome
	w.expectMsg(tWelcome, &wel)
	return w, wel
}

// The launch path: platform's one-time token becomes a game session token,
// which works for game's REST API and the WebSocket.
func TestLaunchedSession(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	s := sessionFor(t, p)
	require.EqualValues(t, p.ID, s.UserID, "session")
	require.EqualValues(t, game, s.GameCode, "session")
	require.Equal(t, "zh-TW", s.Lang, "session")
	require.Equal(t, "Bearer", s.TokenType, "session")
	require.EqualValues(t, 7200, s.ExpiresIn, "session")
	require.NotEmpty(t, s.Token, "session %+v", s)
	resp := e2ekit.Call(t, "GET", gameURL+"/api/game/v1/games/"+game, nil, e2ekit.Bearer(s.Token))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "GET", gameURL+"/api/game/v1/rounds", nil, e2ekit.Bearer(s.Token))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)

	w, wel := loginWith(t, s.Token)
	require.EqualValues(t, p.ID, wel.UserID, "welcome")
	require.EqualValues(t, 10000*credit, wel.Balance, "welcome")
	m := w.spin(reqID(), credit)
	require.EqualValues(t, tSpinResult, m.Type, "spin: %+v", decode[wsError](t, m))

	// the game session token is game's own: platform does not take it
	resp = e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/wallet", nil, e2ekit.Bearer(s.Token))
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
}

func TestSessionRefusals(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	token := launch(t, p, "en")
	resp := startSession(t, token)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = startSession(t, token) // single use
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
	resp = startSession(t, "made-up")
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", gameURL+"/api/game/v1/sessions", map[string]any{}, nil)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)

	// a launch asked for before the player was banned starts no session
	token = launch(t, p, "en")
	resp = e2ekit.Call(t, "PUT", e2ekit.AuthURL+"/internal/v1/users/"+p.ID+"/status", map[string]any{"status": "banned"}, e2ekit.Internal(t))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = startSession(t, token)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
}

// A ban revokes game sessions too: they carry the launching token's version.
func TestRevokedSessionCannotSpin(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	s := sessionFor(t, p)
	w, _ := loginWith(t, s.Token)
	resp := e2ekit.Call(t, "PUT", e2ekit.AuthURL+"/internal/v1/users/"+p.ID+"/status", map[string]any{"status": "banned"}, e2ekit.Internal(t))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	m := w.spin(reqID(), credit)
	require.EqualValues(t, tError, m.Type, "want InvalidToken")
	require.Equal(t, "InvalidToken", decode[wsError](t, m).Code, "want InvalidToken")
	resp = e2ekit.Call(t, "GET", gameURL+"/api/game/v1/rounds", nil, e2ekit.Bearer(s.Token))
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
}
