//go:build e2e

package e2e

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"slotdemo/pkg/e2ekit"
	authv1 "slotdemo/pkg/pb/slotdemo/auth/v1"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/errorx"
	"google.golang.org/grpc/codes"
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

func launchGame(t *testing.T, p e2ekit.Player, code string, body any) e2ekit.Resp {
	t.Helper()
	return e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/api/platform/v1/games/"+code+"/launch", body, e2ekit.Bearer(p.Access))
}

// launchToken launches the game and returns the URL and its token.
func launchToken(t *testing.T, p e2ekit.Player, code string, body any) (*url.URL, string) {
	t.Helper()
	r := launchGame(t, p, code, body)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var v launchView
	r.Into(t, &v)
	require.EqualValues(t, 60, v.ExpiresIn, "expires_in")
	u, err := url.Parse(v.URL)
	require.NoError(t, err)
	return u, u.Query().Get("launch")
}

// redeem uses up a launch token as the provider of the launched game.
func (s *stage) redeem(t *testing.T, token string) e2ekit.Resp {
	t.Helper()
	return s.prov.Call(t, "POST", "/launch/redeem", map[string]any{"token": token})
}

// tokenVersion reads the tv claim of a JWT (no verification: the test only
// compares it with what platform stored).
func tokenVersion(t *testing.T, jwt string) uint32 {
	t.Helper()
	parts := strings.Split(jwt, ".")
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	var c struct {
		TV uint32 `json:"tv"`
	}
	require.NoError(t, json.Unmarshal(raw, &c))
	return c.TV
}

// A launch gives the game's launch URL with a one-time token; redeeming it
// tells game who plays, at which token version, which game and language.
func TestLaunch(t *testing.T) {
	s := newStage(t)
	p := e2ekit.NewPlayer(t, "platform")
	u, token := launchToken(t, p, s.game, map[string]any{"lang": "zh-TW"})
	require.Equal(t, "localhost:5173", u.Host, "launch url")
	require.Equal(t, "zh-TW", u.Query().Get("lang"), "launch url")
	require.True(t, len(token) >= 40, "launch url %s", u)

	r := s.redeem(t, token)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var tk ticket
	r.Into(t, &tk)
	require.EqualValues(t, p.ID, tk.UserID, "ticket")
	require.EqualValues(t, s.game, tk.GameCode, "ticket")
	require.Equal(t, "zh-TW", tk.Lang, "ticket")
	require.EqualValues(t, tokenVersion(t, p.Access), tk.TokenVersion, "ticket")
	// single use
	resp := s.redeem(t, token)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
	resp = s.redeem(t, "made-up")
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)

	// no body: English
	u, _ = launchToken(t, p, s.game, nil)
	require.Equal(t, "en", u.Query().Get("lang"), "default lang in")
}

// A token asked for before the player's tokens were revoked cannot be
// redeemed after.
func TestLaunchTokenVersion(t *testing.T) {
	s := newStage(t)
	p := e2ekit.NewPlayer(t, "platform")
	_, token := launchToken(t, p, s.game, nil)
	e2ekit.SetUserStatus(t, p.ID, authv1.UserStatus_USER_STATUS_BANNED)
	resp := s.redeem(t, token)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
}

func TestLaunchRefusals(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	resp := e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/api/platform/v1/games/"+game+"/launch", nil, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	resp = launchGame(t, p, game, map[string]any{"lang": "fr"})
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = launchGame(t, p, "no-such-game", nil)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)

	code, put := testGame(t) // active, without a launch URL
	resp = launchGame(t, p, code, nil)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
	put(platformv1.GameStatus_GAME_STATUS_ACTIVE, "https://games.example/e2e?skin=dark")
	u, _ := launchToken(t, p, code, nil)
	require.Equal(t, "games.example", u.Host, "launch url keeps its own query")
	require.Equal(t, "dark", u.Query().Get("skin"), "launch url keeps its own query")
	require.NotEmpty(t, u.Query().Get("launch"), "launch url keeps its own query: %s", u)
	put(platformv1.GameStatus_GAME_STATUS_MAINTENANCE, "https://games.example/e2e")
	resp = launchGame(t, p, code, nil)
	require.Equal(t, 503, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Maintenance", resp.Error.Code)
	put(platformv1.GameStatus_GAME_STATUS_HIDDEN, "https://games.example/e2e")
	resp = launchGame(t, p, code, nil)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)

	_, err := games(t).PutGame(ctx, &platformv1.PutGameRequest{Code: code, Provider: "any", Name: "E2E",
		Status: platformv1.GameStatus_GAME_STATUS_ACTIVE, LaunchUrl: "javascript:alert(1)"})
	requireRefused(t, err, codes.InvalidArgument, errorx.ErrorCodeInvalidRequest)
}

// demoLaunch asks for a demo launch with no sign-in.
func demoLaunch(t *testing.T, code string, body any) e2ekit.Resp {
	t.Helper()
	return e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/api/platform/v1/games/"+code+"/demo", body, nil)
}

// A demo launch needs no sign-in, and its ticket has no player: redeeming
// it links no one to the provider.
func TestDemoLaunch(t *testing.T) {
	s := newStage(t)
	r := demoLaunch(t, s.game, map[string]any{"lang": "zh-TW"})
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var v launchView
	r.Into(t, &v)
	u, err := url.Parse(v.URL)
	require.NoError(t, err)
	require.Equal(t, "localhost:5173", u.Host, "launch url")
	require.Equal(t, "zh-TW", u.Query().Get("lang"), "launch url")
	token := u.Query().Get("launch")

	resp := s.redeem(t, token)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	var tk struct {
		ticket
		Demo bool `json:"demo"`
	}
	resp.Into(t, &tk)
	require.True(t, tk.Demo, "ticket: %s", resp.Raw)
	require.Empty(t, tk.UserID, "ticket")
	require.Zero(t, tk.TokenVersion, "ticket")
	require.Equal(t, s.game, tk.GameCode, "ticket")
	require.Equal(t, "zh-TW", tk.Lang, "ticket")
	// single use, like any launch token
	resp = s.redeem(t, token)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)

	// a real launch ticket carries no demo flag
	_, realToken := launchToken(t, e2ekit.NewPlayer(t, "platform"), s.game, nil)
	resp = s.redeem(t, realToken)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	require.NotContains(t, string(resp.Raw), `"demo"`)
}

func TestDemoLaunchRefusals(t *testing.T) {
	resp := demoLaunch(t, game, map[string]any{"lang": "fr"})
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	resp = demoLaunch(t, "no-such-game", nil)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)

	code, put := testGame(t)
	put(platformv1.GameStatus_GAME_STATUS_MAINTENANCE, "https://games.example/e2e")
	resp = demoLaunch(t, code, nil)
	require.Equal(t, 503, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Maintenance", resp.Error.Code)
	put(platformv1.GameStatus_GAME_STATUS_HIDDEN, "https://games.example/e2e")
	resp = demoLaunch(t, code, nil)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
}

// The lobby's games and announcements, for anyone: no sign-in, no balance.
func TestShowcase(t *testing.T) {
	s := newStage(t)
	resp := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/games", nil, nil)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	var v struct {
		Games []struct {
			Code string `json:"code"`
		} `json:"games"`
		Announcements []any `json:"announcements"`
	}
	resp.Into(t, &v)
	found := false
	for _, g := range v.Games {
		found = found || g.Code == s.game
	}
	require.True(t, found, "the stage's game is listed: %s", resp.Raw)
	require.NotNil(t, v.Announcements)
	require.NotContains(t, string(resp.Raw), `"balance"`)
}
