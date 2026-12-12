//go:build e2e

package e2e

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

type launchView struct {
	URL       string `json:"url"`
	ExpiresIn int    `json:"expires_in"`
}

type ticket struct {
	UserID       string `json:"user_id"`
	TokenVersion uint32 `json:"tv"`
	GameCode     string `json:"game_code"`
	Lang         string `json:"lang"`
}

func launchGame(t *testing.T, p player, code string, body any) resp {
	t.Helper()
	return call(t, "POST", platformURL+"/api/platform/v1/games/"+code+"/launch", body, bearer(p.Access))
}

// launchToken launches the game and returns the URL and its token.
func launchToken(t *testing.T, p player, code string, body any) (*url.URL, string) {
	t.Helper()
	r := launchGame(t, p, code, body)
	expect(t, r, 200, "")
	var v launchView
	r.into(t, &v)
	if v.ExpiresIn != 60 {
		t.Fatalf("expires_in %d", v.ExpiresIn)
	}
	u, err := url.Parse(v.URL)
	if err != nil {
		t.Fatal(err)
	}
	return u, u.Query().Get("launch")
}

func redeem(t *testing.T, token string) resp {
	t.Helper()
	return internalCall(t, "POST", "/launch/redeem", map[string]any{"token": token})
}

// tokenVersion reads the tv claim of a JWT (no verification: the test only
// compares it with what platform stored).
func tokenVersion(t *testing.T, jwt string) uint32 {
	t.Helper()
	parts := strings.Split(jwt, ".")
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		TV uint32 `json:"tv"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c.TV
}

// A launch gives the game's launch URL with a one-time token; redeeming it
// tells game who plays, at which token version, which game and language.
func TestLaunch(t *testing.T) {
	p := newPlayer(t)
	u, token := launchToken(t, p, game, map[string]any{"lang": "zh-TW"})
	if u.Host != "localhost:5173" || u.Query().Get("lang") != "zh-TW" || len(token) < 40 {
		t.Fatalf("launch url %s", u)
	}

	r := redeem(t, token)
	expect(t, r, 200, "")
	var tk ticket
	r.into(t, &tk)
	if tk.UserID != p.ID || tk.GameCode != game || tk.Lang != "zh-TW" || tk.TokenVersion != tokenVersion(t, p.Access) {
		t.Fatalf("ticket %+v", tk)
	}
	// single use
	expect(t, redeem(t, token), 401, "InvalidToken")
	expect(t, redeem(t, "made-up"), 401, "InvalidToken")

	// no body: English
	u, _ = launchToken(t, p, game, nil)
	if u.Query().Get("lang") != "en" {
		t.Fatalf("default lang in %s", u)
	}
}

// A token asked for before the player's tokens were revoked cannot be
// redeemed after.
func TestLaunchTokenVersion(t *testing.T) {
	p := newPlayer(t)
	_, token := launchToken(t, p, game, nil)
	expect(t, call(t, "PUT", authURL+"/internal/v1/users/"+p.ID+"/status", map[string]any{"status": "banned"}, internal(t)), 200, "")
	expect(t, redeem(t, token), 401, "InvalidToken")
}

func TestLaunchRefusals(t *testing.T) {
	p := newPlayer(t)
	expect(t, call(t, "POST", platformURL+"/api/platform/v1/games/"+game+"/launch", nil, nil), 401, "")
	expect(t, launchGame(t, p, game, map[string]any{"lang": "fr"}), 400, "InvalidRequest")
	expect(t, launchGame(t, p, "no-such-game", nil), 404, "NotFound")

	code := testGame(t) // active, without a launch URL
	expect(t, launchGame(t, p, code, nil), 404, "NotFound")
	put := func(status, launchURL string) {
		expect(t, internalCall(t, "PUT", "/games/"+code, map[string]any{"name": "E2E", "status": status, "launch_url": launchURL}), 200, "")
	}
	put("active", "https://games.example/e2e?skin=dark")
	u, _ := launchToken(t, p, code, nil)
	if u.Host != "games.example" || u.Query().Get("skin") != "dark" || u.Query().Get("launch") == "" {
		t.Fatalf("launch url keeps its own query: %s", u)
	}
	put("maintenance", "https://games.example/e2e")
	expect(t, launchGame(t, p, code, nil), 503, "Maintenance")
	put("hidden", "https://games.example/e2e")
	expect(t, launchGame(t, p, code, nil), 404, "NotFound")

	expect(t, internalCall(t, "PUT", "/games/"+code, map[string]any{"name": "E2E", "status": "active", "launch_url": "javascript:alert(1)"}), 400, "InvalidRequest")
	expect(t, call(t, "POST", platformURL+"/internal/v1/launch/redeem", map[string]any{"token": "x"}, nil), 403, "Forbidden")
}
