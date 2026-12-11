//go:build e2e

package e2e

import (
	"fmt"
	"testing"
	"time"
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

func getLobby(t *testing.T, p player) lobby {
	t.Helper()
	r := call(t, "GET", platformURL+"/api/platform/v1/lobby", nil, bearer(p.Access))
	expect(t, r, 200, "")
	var l lobby
	r.into(t, &l)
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

func internalCall(t *testing.T, method, path string, body any) resp {
	t.Helper()
	return call(t, method, platformURL+"/internal/v1"+path, body, internal(t))
}

// testGame adds a game of its own to the catalog for the test, so the real
// game is never changed, and removes it afterwards.
func testGame(t *testing.T) string {
	t.Helper()
	code := fmt.Sprintf("e2e-%d", time.Now().UnixNano())
	expect(t, internalCall(t, "PUT", "/games/"+code, map[string]any{"name": "E2E", "status": "active", "sort": 99}), 200, "")
	t.Cleanup(func() { internalCall(t, "DELETE", "/games/"+code, nil) })
	return code
}

// The lobby lists the seeded game with the player's balance, created on
// first use with the signup bonus.
func TestLobby(t *testing.T) {
	expect(t, call(t, "GET", platformURL+"/api/platform/v1/lobby", nil, nil), 401, "")
	p := newPlayer(t)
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
	p := newPlayer(t)
	code := testGame(t)
	if st, _ := getLobby(t, p).game(code); st != "active" {
		t.Fatalf("new game status %q", st)
	}
	expect(t, internalCall(t, "PUT", "/games/"+code, map[string]any{"name": "E2E", "status": "maintenance", "sort": 99}), 200, "")
	if st, _ := getLobby(t, p).game(code); st != "maintenance" {
		t.Fatalf("status %q, want maintenance", st)
	}
	expect(t, internalCall(t, "PUT", "/games/"+code, map[string]any{"name": "E2E", "status": "hidden", "sort": 99}), 200, "")
	if _, ok := getLobby(t, p).game(code); ok {
		t.Fatalf("hidden game listed")
	}

	// admin still sees it
	r := internalCall(t, "GET", "/games", nil)
	expect(t, r, 200, "")
	var all []struct{ Code, Status string }
	r.into(t, &all)
	found := false
	for _, g := range all {
		found = found || g.Code == code && g.Status == "hidden"
	}
	if !found {
		t.Fatalf("admin list %+v", all)
	}

	expect(t, internalCall(t, "DELETE", "/games/"+code, nil), 200, "")
	expect(t, internalCall(t, "DELETE", "/games/"+code, nil), 404, "NotFound")
}

func TestGameValidation(t *testing.T) {
	expect(t, internalCall(t, "PUT", "/games/Bad_Code", map[string]any{"name": "x", "status": "active"}), 400, "InvalidRequest")
	expect(t, internalCall(t, "PUT", "/games/e2e-bad", map[string]any{"name": "x", "status": "open"}), 400, "InvalidRequest")
	expect(t, internalCall(t, "PUT", "/games/e2e-bad", map[string]any{"status": "active"}), 400, "InvalidRequest")
	expect(t, call(t, "GET", platformURL+"/internal/v1/games", nil, nil), 403, "Forbidden")
}

// Announcements are shown within their window only.
func TestAnnouncementWindow(t *testing.T) {
	p := newPlayer(t)
	now := time.Now().UTC()
	create := func(body map[string]any) string {
		t.Helper()
		body["operator"] = "e2e"
		r := internalCall(t, "POST", "/announcements", body)
		expect(t, r, 200, "")
		var a struct{ ID string }
		r.into(t, &a)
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
	expect(t, internalCall(t, "PUT", "/announcements/"+future,
		map[string]any{"text": "e2e later", "starts_at": now.Add(-time.Minute), "operator": "e2e"}), 200, "")
	if !getLobby(t, p).announced(future) {
		t.Fatalf("updated announcement not shown")
	}

	expect(t, internalCall(t, "DELETE", "/announcements/"+always, nil), 200, "")
	if getLobby(t, p).announced(always) {
		t.Fatalf("deleted announcement shown")
	}
	expect(t, internalCall(t, "DELETE", "/announcements/"+always, nil), 404, "NotFound")
	expect(t, internalCall(t, "PUT", "/announcements/"+always, map[string]any{"text": "x", "operator": "e2e"}), 404, "NotFound")
}

func TestAnnouncementValidation(t *testing.T) {
	now := time.Now().UTC()
	expect(t, internalCall(t, "POST", "/announcements", map[string]any{"operator": "e2e"}), 400, "InvalidRequest")
	expect(t, internalCall(t, "POST", "/announcements", map[string]any{"text": "x"}), 400, "InvalidRequest")
	expect(t, internalCall(t, "POST", "/announcements",
		map[string]any{"text": "x", "operator": "e2e", "starts_at": now, "ends_at": now}), 400, "InvalidRequest")
}
