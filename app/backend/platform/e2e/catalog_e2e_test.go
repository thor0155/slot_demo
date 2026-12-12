//go:build e2e

package e2e

import (
	"fmt"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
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
	e2ekit.Expect(t, r, 200, "")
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
		e2ekit.Expect(t, internalCall(t, "PUT", "/games/"+code, map[string]any{"provider": p.Code, "name": "E2E",
			"status": status, "sort": 99, "launch_url": launchURL}), 200, "")
	}
	put("active", "")
	return code, put
}

// The lobby lists the seeded game with the player's balance, created on
// first use with the signup bonus.
func TestLobby(t *testing.T) {
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/lobby", nil, nil), 401, "")
	p := e2ekit.NewPlayer(t, "platform")
	l := getLobby(t, p)
	if st, ok := l.game(game); !ok || st != "active" {
		t.Fatalf("lobby games %+v", l.Games)
	}
	if l.Balance != signupBonus {
		t.Fatalf("balance %d, want %d", l.Balance, signupBonus)
	}
	if len(l.Announcements) == 0 {
		t.Fatalf("no announcements")
	}
}

// A game in maintenance is listed with its status; a hidden one is not.
func TestLobbyGameStatus(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	code, put := testGame(t)
	if st, _ := getLobby(t, p).game(code); st != "active" {
		t.Fatalf("new game status %q", st)
	}
	put("maintenance", "")
	if st, _ := getLobby(t, p).game(code); st != "maintenance" {
		t.Fatalf("status %q, want maintenance", st)
	}
	put("hidden", "")
	if _, ok := getLobby(t, p).game(code); ok {
		t.Fatalf("hidden game listed")
	}

	// admin still sees it
	r := internalCall(t, "GET", "/games", nil)
	e2ekit.Expect(t, r, 200, "")
	var all []struct{ Code, Status, Provider string }
	r.Into(t, &all)
	found := false
	for _, g := range all {
		found = found || g.Code == code && g.Status == "hidden" && g.Provider != ""
	}
	if !found {
		t.Fatalf("admin list %+v", all)
	}

	e2ekit.Expect(t, internalCall(t, "DELETE", "/games/"+code, nil), 200, "")
	e2ekit.Expect(t, internalCall(t, "DELETE", "/games/"+code, nil), 404, "NotFound")
}

func TestGameValidation(t *testing.T) {
	p := e2ekit.NewProvider(t)
	e2ekit.Expect(t, internalCall(t, "PUT", "/games/Bad_Code", map[string]any{"provider": p.Code, "name": "x", "status": "active"}), 400, "InvalidRequest")
	e2ekit.Expect(t, internalCall(t, "PUT", "/games/e2e-bad", map[string]any{"provider": p.Code, "name": "x", "status": "open"}), 400, "InvalidRequest")
	e2ekit.Expect(t, internalCall(t, "PUT", "/games/e2e-bad", map[string]any{"provider": p.Code, "status": "active"}), 400, "InvalidRequest")
	// every game has a provider that exists
	e2ekit.Expect(t, internalCall(t, "PUT", "/games/e2e-bad", map[string]any{"name": "x", "status": "active"}), 400, "InvalidRequest")
	e2ekit.Expect(t, internalCall(t, "PUT", "/games/e2e-bad", map[string]any{"provider": "no-such-provider", "name": "x", "status": "active"}), 400, "InvalidRequest")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/internal/v1/games", nil, nil), 403, "Forbidden")
}

// Announcements are shown within their window only.
func TestAnnouncementWindow(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	now := time.Now().UTC()
	create := func(body map[string]any) string {
		t.Helper()
		body["operator"] = "e2e"
		r := internalCall(t, "POST", "/announcements", body)
		e2ekit.Expect(t, r, 200, "")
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
		if l.announced(id) != want {
			t.Fatalf("announcement %s shown %v, want %v: %+v", id, !want, want, l.Announcements)
		}
	}

	// moving the window shows it
	e2ekit.Expect(t, internalCall(t, "PUT", "/announcements/"+future,
		map[string]any{"text": "e2e later", "starts_at": now.Add(-time.Minute), "operator": "e2e"}), 200, "")
	if !getLobby(t, p).announced(future) {
		t.Fatalf("updated announcement not shown")
	}

	e2ekit.Expect(t, internalCall(t, "DELETE", "/announcements/"+always, nil), 200, "")
	if getLobby(t, p).announced(always) {
		t.Fatalf("deleted announcement shown")
	}
	e2ekit.Expect(t, internalCall(t, "DELETE", "/announcements/"+always, nil), 404, "NotFound")
	e2ekit.Expect(t, internalCall(t, "PUT", "/announcements/"+always, map[string]any{"text": "x", "operator": "e2e"}), 404, "NotFound")
}

func TestAnnouncementValidation(t *testing.T) {
	now := time.Now().UTC()
	e2ekit.Expect(t, internalCall(t, "POST", "/announcements", map[string]any{"operator": "e2e"}), 400, "InvalidRequest")
	e2ekit.Expect(t, internalCall(t, "POST", "/announcements", map[string]any{"text": "x"}), 400, "InvalidRequest")
	e2ekit.Expect(t, internalCall(t, "POST", "/announcements",
		map[string]any{"text": "x", "operator": "e2e", "starts_at": now, "ends_at": now}), 400, "InvalidRequest")
}
