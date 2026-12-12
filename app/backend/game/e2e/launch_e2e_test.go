//go:build e2e

package e2e

import (
	"net/url"
	"testing"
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
func launch(t *testing.T, p player, lang string) string {
	t.Helper()
	r := call(t, "POST", platformURL+"/api/platform/v1/games/"+game+"/launch", map[string]any{"lang": lang}, bearer(p.Access))
	expect(t, r, 200, "")
	var v struct{ URL string }
	r.into(t, &v)
	u, err := url.Parse(v.URL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("launch")
}

func startSession(t *testing.T, launchToken string) resp {
	t.Helper()
	return call(t, "POST", gameURL+"/api/game/v1/sessions", map[string]any{"launch_token": launchToken}, nil)
}

// sessionFor launches the game for the player and starts a game session.
func sessionFor(t *testing.T, p player) gameSession {
	t.Helper()
	r := startSession(t, launch(t, p, "zh-TW"))
	expect(t, r, 200, "")
	var s gameSession
	r.into(t, &s)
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
// which works for game's REST API and the WebSocket like a player token.
func TestLaunchedSession(t *testing.T) {
	p := newPlayer(t)
	s := sessionFor(t, p)
	if s.UserID != p.ID || s.GameCode != game || s.Lang != "zh-TW" || s.TokenType != "Bearer" || s.ExpiresIn != 7200 || s.Token == "" {
		t.Fatalf("session %+v", s)
	}
	expect(t, call(t, "GET", gameURL+"/api/game/v1/games/"+game, nil, bearer(s.Token)), 200, "")
	expect(t, call(t, "GET", gameURL+"/api/game/v1/rounds", nil, bearer(s.Token)), 200, "")

	w, wel := loginWith(t, s.Token)
	if wel.UserID != p.ID || wel.Balance != 10000*credit {
		t.Fatalf("welcome %+v", wel)
	}
	if m := w.spin(reqID(), credit); m.Type != tSpinResult {
		t.Fatalf("spin: type %d %+v", m.Type, decode[wsError](t, m))
	}

	// the game session token is game's own: platform does not take it
	expect(t, call(t, "GET", platformURL+"/api/platform/v1/wallet", nil, bearer(s.Token)), 401, "InvalidToken")
}

func TestSessionRefusals(t *testing.T) {
	p := newPlayer(t)
	token := launch(t, p, "en")
	expect(t, startSession(t, token), 200, "")
	expect(t, startSession(t, token), 401, "InvalidToken") // single use
	expect(t, startSession(t, "made-up"), 401, "InvalidToken")
	expect(t, call(t, "POST", gameURL+"/api/game/v1/sessions", map[string]any{}, nil), 400, "InvalidRequest")

	// a launch asked for before the player was banned starts no session
	token = launch(t, p, "en")
	expect(t, call(t, "PUT", authURL+"/internal/v1/users/"+p.ID+"/status", map[string]any{"status": "banned"}, internal(t)), 200, "")
	expect(t, startSession(t, token), 401, "InvalidToken")
}

// A ban revokes game sessions too: they carry the launching token's version.
func TestRevokedSessionCannotSpin(t *testing.T) {
	p := newPlayer(t)
	s := sessionFor(t, p)
	w, _ := loginWith(t, s.Token)
	expect(t, call(t, "PUT", authURL+"/internal/v1/users/"+p.ID+"/status", map[string]any{"status": "banned"}, internal(t)), 200, "")
	m := w.spin(reqID(), credit)
	if m.Type != tError || decode[wsError](t, m).Code != "InvalidToken" {
		t.Fatalf("want InvalidToken, got %d", m.Type)
	}
	expect(t, call(t, "GET", gameURL+"/api/game/v1/rounds", nil, bearer(s.Token)), 401, "InvalidToken")
}
