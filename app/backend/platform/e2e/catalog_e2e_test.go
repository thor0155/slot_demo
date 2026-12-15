//go:build e2e

package e2e

import (
	"fmt"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

	"github.com/stretchr/testify/require"
)

type lobby struct {
	Games []struct {
		Code   string `json:"code"`
		Name   string `json:"name"`
		Status string `json:"status"`
	} `json:"games"`
	Announcements []struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	} `json:"announcements"`
	Balance int64 `json:"balance"`
}

func getLobby(t *testing.T, p e2ekit.Player) lobby {
	t.Helper()
	r := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/lobby", nil, e2ekit.Bearer(p.Access))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var l lobby
	r.Into(t, &l)
	return l
}

func (l lobby) game(code string) (string, bool) {
	for _, g := range l.Games {
		if g.Code == code {
			return g.Status, true
		}
	}
	return "", false
}

func (l lobby) announced(id string) bool {
	for _, a := range l.Announcements {
		if a.ID == id {
			return true
		}
	}
	return false
}

func internalCall(t *testing.T, method, path string, body any) e2ekit.Resp {
	t.Helper()
	return e2ekit.Call(t, method, e2ekit.PlatformURL+"/internal/v1"+path, body, e2ekit.Internal(t))
}

// testGame adds a game of a provider of the test's own to the catalog (active,
// without a launch URL), so the real game is never changed; the provider's
// cleanup removes both. put replaces its status and launch URL.
func testGame(t *testing.T) (code string, put func(status, launchURL string)) {
	t.Helper()
	p := e2ekit.NewProvider(t)
	code = fmt.Sprintf("e2e-%d", time.Now().UnixNano())
	put = func(status, launchURL string) {
		t.Helper()
		resp := internalCall(t, "PUT", "/games/"+code, map[string]any{"provider": p.Code, "name": "E2E",
			"status": status, "sort": 99, "launch_url": launchURL})
		require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	}
	put("active", "")
	return code, put
}

// The lobby lists the seeded game with the player's balance, created on
// first use with the signup bonus.
func TestLobby(t *testing.T) {
	resp := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/lobby", nil, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	p := e2ekit.NewPlayer(t, "platform")
	l := getLobby(t, p)
	st, ok := l.game(game)
	require.True(t, ok, "lobby games %+v", l.Games)
	require.Equal(t, "active", st, "lobby games")
	require.EqualValues(t, signupBonus, l.Balance, "balance")
	require.NotEmpty(t, l.Announcements, "no announcements")
}

// A game in maintenance is listed with its status; a hidden one is not.
func TestLobbyGameStatus(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	code, put := testGame(t)
	st, _ := getLobby(t, p).game(code)
	require.Equal(t, "active", st, "new game status")
	put("maintenance", "")
	st, _ = getLobby(t, p).game(code)
	require.Equal(t, "maintenance", st, "status")
	put("hidden", "")
	_, ok := getLobby(t, p).game(code)
	require.False(t, ok, "hidden game listed")

	// admin still sees it
	r := internalCall(t, "GET", "/games", nil)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var all []struct{ Code, Status, Provider string }
	r.Into(t, &all)
	found := false
	for _, g := range all {
		found = found || g.Code == code && g.Status == "hidden" && g.Provider != ""
	}
	require.True(t, found, "admin list %+v", all)

	resp := internalCall(t, "DELETE", "/games/"+code, nil)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = internalCall(t, "DELETE", "/games/"+code, nil)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
}

func TestGameValidation(t *testing.T) {
	p := e2ekit.NewProvider(t)
	resp := internalCall(t, "PUT", "/games/Bad_Code", map[string]any{"provider": p.Code, "name": "x", "status": "active"})
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = internalCall(t, "PUT", "/games/e2e-bad", map[string]any{"provider": p.Code, "name": "x", "status": "open"})
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = internalCall(t, "PUT", "/games/e2e-bad", map[string]any{"provider": p.Code, "status": "active"})
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	// every game has a provider that exists
	resp = internalCall(t, "PUT", "/games/e2e-bad", map[string]any{"name": "x", "status": "active"})
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = internalCall(t, "PUT", "/games/e2e-bad", map[string]any{"provider": "no-such-provider", "name": "x", "status": "active"})
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/internal/v1/games", nil, nil)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
}

// Announcements are shown within their window only.
func TestAnnouncementWindow(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	now := time.Now().UTC()
	create := func(body map[string]any) string {
		t.Helper()
		body["operator"] = "e2e"
		r := internalCall(t, "POST", "/announcements", body)
		require.Equal(t, 200, r.Status, "%s", r.Raw)
		var a struct{ ID string }
		r.Into(t, &a)
		t.Cleanup(func() { internalCall(t, "DELETE", "/announcements/"+a.ID, nil) })
		return a.ID
	}
	always := create(map[string]any{"text": "e2e always"})
	current := create(map[string]any{"text": "e2e now", "starts_at": now.Add(-time.Hour), "ends_at": now.Add(time.Hour)})
	future := create(map[string]any{"text": "e2e later", "starts_at": now.Add(time.Hour)})
	past := create(map[string]any{"text": "e2e over", "ends_at": now.Add(-time.Minute)})

	l := getLobby(t, p)
	for id, want := range map[string]bool{always: true, current: true, future: false, past: false} {
		require.Equal(t, want, l.announced(id), "announcement %s: %+v", id, l.Announcements)
	}

	// moving the window shows it
	resp := internalCall(t, "PUT", "/announcements/"+future,
		map[string]any{"text": "e2e later", "starts_at": now.Add(-time.Minute), "operator": "e2e"})
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	require.True(t, getLobby(t, p).announced(future), "updated announcement not shown")

	resp = internalCall(t, "DELETE", "/announcements/"+always, nil)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	require.False(t, getLobby(t, p).announced(always), "deleted announcement shown")
	resp = internalCall(t, "DELETE", "/announcements/"+always, nil)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
	resp = internalCall(t, "PUT", "/announcements/"+always, map[string]any{"text": "x", "operator": "e2e"})
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
}

func TestAnnouncementValidation(t *testing.T) {
	now := time.Now().UTC()
	resp := internalCall(t, "POST", "/announcements", map[string]any{"operator": "e2e"})
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = internalCall(t, "POST", "/announcements", map[string]any{"text": "x"})
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = internalCall(t, "POST", "/announcements",
		map[string]any{"text": "x", "operator": "e2e", "starts_at": now, "ends_at": now})
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
}
