//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
)

type game struct {
	Code      string  `json:"code"`
	Provider  string  `json:"provider"`
	Name      string  `json:"name"`
	Status    string  `json:"status"`
	Sort      int     `json:"sort"`
	LaunchURL string  `json:"launch_url"`
	IconURL   *string `json:"icon_url"`
}

type announcement struct {
	ID       string     `json:"id"`
	Text     string     `json:"text"`
	Sort     int        `json:"sort"`
	StartsAt *time.Time `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at"`
	Operator string     `json:"operator"`
}

func findGame(t *testing.T, a *Admin, code string) *game {
	t.Helper()
	r := call(t, "GET", "/games", nil, a)
	e2ekit.Expect(t, r, 200, "")
	var list []game
	r.Into(t, &list)
	for _, g := range list {
		if g.Code == code {
			return &g
		}
	}
	return nil
}

func auditsOf(t *testing.T, action, targetType, target string) []struct {
	AdminID string          `json:"admin_id"`
	Before  json.RawMessage `json:"before"`
	After   json.RawMessage `json:"after"`
	Reason  string          `json:"reason"`
} {
	t.Helper()
	r := call(t, "GET", "/audit-logs?action="+action+"&target_type="+targetType+"&target_id="+target, nil, superAdmin(t))
	e2ekit.Expect(t, r, 200, "")
	var logs []struct {
		AdminID string          `json:"admin_id"`
		Before  json.RawMessage `json:"before"`
		After   json.RawMessage `json:"after"`
		Reason  string          `json:"reason"`
	}
	r.Into(t, &logs)
	return logs
}

func pngIcon(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 256, 256))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// getIcon fetches an icon from admin's public path, without a token.
func getIcon(t *testing.T, path, etag string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest("GET", strings.TrimSuffix(adminURL, "/api/admin/v1")+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	res, err := e2ekit.HTTP.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, b
}

func TestCatalogGames(t *testing.T) {
	p := e2ekit.NewProvider(t) // its cleanup removes the test's games
	viewer, operator := signedIn(t, "viewer"), signedIn(t, "operator")
	code := "e2e-adm" + itoa(time.Now().UnixNano()%1e12)
	path := "/games/" + code
	in := map[string]any{"provider": p.Code, "name": "Admin E2E", "status": "hidden", "sort": 7,
		"launch_url": "http://localhost:5173/", "reason": "new title"}

	e2ekit.Expect(t, call(t, "GET", "/games", nil, viewer), 403, "Forbidden")
	e2ekit.Expect(t, call(t, "PUT", path, in, viewer), 403, "Forbidden")
	e2ekit.Expect(t, call(t, "GET", "/providers", nil, viewer), 403, "Forbidden")

	bad := map[string]any{"provider": p.Code, "name": "x", "status": "gone", "launch_url": "http://localhost/"}
	e2ekit.Expect(t, call(t, "PUT", path, bad, operator), 400, "InvalidRequest")
	unknown := map[string]any{"provider": "no-such-provider", "name": "x", "status": "active", "launch_url": "http://localhost/"}
	if r := call(t, "PUT", path, unknown, operator); r.Status < 400 || r.Status >= 500 {
		t.Fatalf("unknown provider: %d %s", r.Status, r.Raw)
	}

	r := call(t, "GET", "/providers", nil, operator)
	e2ekit.Expect(t, r, 200, "")
	if !strings.Contains(string(r.Raw), `"code":"`+p.Code+`"`) {
		t.Fatalf("providers: %s", r.Raw)
	}

	in["create"] = true
	r = call(t, "PUT", path, in, operator)
	e2ekit.Expect(t, r, 200, "")
	// adding it again is a conflict, not a silent replace
	e2ekit.Expect(t, call(t, "PUT", path, map[string]any{"provider": p.Code, "name": "Other", "status": "active",
		"create": true}, operator), 409, "Conflict")
	delete(in, "create")
	g := findGame(t, operator, code)
	if g == nil || g.Name != "Admin E2E" || g.Status != "hidden" || g.Sort != 7 || g.Provider != p.Code || g.IconURL != nil {
		t.Fatalf("game after put: %+v", g)
	}
	// a game never changes provider (platform refuses it)
	other := e2ekit.NewProvider(t)
	e2ekit.Expect(t, call(t, "PUT", path, map[string]any{"provider": other.Code, "name": "Moved", "status": "active"}, operator), 409, "Conflict")
	in["status"], in["reason"] = "active", "launch"
	e2ekit.Expect(t, call(t, "PUT", path, in, operator), 200, "")
	logs := auditsOf(t, "game.put", "game", code)
	if len(logs) != 2 || logs[0].AdminID != operator.ID || logs[0].Reason != "launch" ||
		!strings.Contains(string(logs[0].Before), `"status":"hidden"`) || !strings.Contains(string(logs[0].After), `"status":"active"`) ||
		string(logs[1].Before) != "null" {
		t.Fatalf("game.put audit: %+v", logs)
	}

	// the icon: an upload, then admin's public copy of platform's
	e2ekit.Expect(t, call(t, "PUT", path+"/icon", []byte("not an image"), operator), 400, "")
	icon := pngIcon(t)
	h := operator.auth()
	h["Content-Type"] = "image/png"
	e2ekit.Expect(t, e2ekit.Call(t, "PUT", adminURL+path+"/icon", icon, h), 200, "")
	g = findGame(t, operator, code)
	if g == nil || g.IconURL == nil || !strings.HasPrefix(*g.IconURL, "/api/admin/v1/games/"+code+"/icon?v=") {
		t.Fatalf("icon url: %+v", g)
	}
	res, body := getIcon(t, *g.IconURL, "")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || !bytes.Equal(body, icon) {
		t.Fatalf("icon: %d %s %d bytes", res.StatusCode, res.Header.Get("Content-Type"), len(body))
	}
	if etag := res.Header.Get("ETag"); etag != "" {
		if res, _ := getIcon(t, *g.IconURL, etag); res.StatusCode != 304 {
			t.Fatalf("icon with its etag: %d", res.StatusCode)
		}
	}
	if res, _ := getIcon(t, "/api/admin/v1/games/no-such-game/icon", ""); res.StatusCode != 404 {
		t.Fatalf("missing icon: %d", res.StatusCode)
	}
	if logs := auditsOf(t, "game.icon", "game", code); len(logs) != 1 || !strings.Contains(string(logs[0].After), `"bytes":`) {
		t.Fatalf("game.icon audit: %+v", logs)
	}

	e2ekit.Expect(t, call(t, "DELETE", path, nil, viewer), 403, "Forbidden")
	e2ekit.Expect(t, call(t, "DELETE", path, map[string]any{"reason": "retired"}, operator), 200, "")
	if findGame(t, operator, code) != nil {
		t.Fatal("the game is still listed")
	}
	e2ekit.Expect(t, call(t, "DELETE", path, nil, operator), 404, "")
	if logs := auditsOf(t, "game.delete", "game", code); len(logs) != 1 || logs[0].Reason != "retired" ||
		!strings.Contains(string(logs[0].Before), `"name":"Admin E2E"`) {
		t.Fatalf("game.delete audit: %+v", logs)
	}
}

// An add whose entry was lost (platform made the game, the audit insert
// failed): the same add again records it, instead of a Conflict.
func TestCatalogAddRetryRecordsALostEntry(t *testing.T) {
	p := e2ekit.NewProvider(t)
	operator := signedIn(t, "operator")
	code := "e2e-late" + itoa(time.Now().UnixNano()%1e9)
	path := "/games/" + code
	in := map[string]any{"provider": p.Code, "name": "Late", "status": "hidden", "sort": 3, "launch_url": "http://localhost:5173/"}
	// the first attempt's effect, without its entry
	e2ekit.Expect(t, e2ekit.Call(t, "PUT", e2ekit.PlatformURL+"/internal/v1/games/"+code, in, e2ekit.Internal(t)), 200, "")

	// other fields: the code is taken
	e2ekit.Expect(t, call(t, "PUT", path, map[string]any{"provider": p.Code, "name": "Other", "status": "hidden", "sort": 3,
		"launch_url": "http://localhost:5173/", "create": true}, operator), 409, "Conflict")
	add := map[string]any{"create": true, "reason": "retry"}
	for k, v := range in {
		add[k] = v
	}
	e2ekit.Expect(t, call(t, "PUT", path, add, operator), 200, "")
	logs := auditsOf(t, "game.put", "game", code)
	if len(logs) != 1 || logs[0].Reason != "retry" || string(logs[0].Before) != "null" ||
		!strings.Contains(string(logs[0].After), `"recorded_late":true`) || !strings.Contains(string(logs[0].After), `"name":"Late"`) {
		t.Fatalf("late game.put: %+v", logs)
	}
	// recorded once: another add is a conflict now
	e2ekit.Expect(t, call(t, "PUT", path, add, operator), 409, "Conflict")
}

// A delete whose entry was lost (platform removed the game, the audit
// insert failed): the retry finds the game gone and records it then.
func TestCatalogDeleteRetryRecordsALostEntry(t *testing.T) {
	p := e2ekit.NewProvider(t)
	operator := signedIn(t, "operator")
	code := p.AddGame(t, "http://localhost:5173/")
	path := "/games/" + code
	e2ekit.Expect(t, call(t, "PUT", path, map[string]any{"provider": p.Code, "name": "Lost", "status": "active"}, operator), 200, "")
	// the first attempt's effect, without its entry
	e2ekit.Expect(t, e2ekit.Call(t, "DELETE", e2ekit.PlatformURL+"/internal/v1/games/"+code, nil, e2ekit.Internal(t)), 200, "")

	e2ekit.Expect(t, call(t, "DELETE", path, map[string]any{"reason": "retry"}, operator), 200, "")
	logs := auditsOf(t, "game.delete", "game", code)
	if len(logs) != 1 || logs[0].Reason != "retry" || string(logs[0].After) != `{"recorded_late":true}` ||
		!strings.Contains(string(logs[0].Before), `"name":"Lost"`) {
		t.Fatalf("game.delete audit: %+v", logs)
	}
	// recorded once; a code never seen is simply not found
	e2ekit.Expect(t, call(t, "DELETE", path, nil, operator), 404, "")
	e2ekit.Expect(t, call(t, "DELETE", "/games/e2e-never-"+itoa(time.Now().UnixNano()%1e9), nil, operator), 404, "")
}

func TestAnnouncements(t *testing.T) {
	viewer, operator := signedIn(t, "viewer"), signedIn(t, "operator")
	e2ekit.Expect(t, call(t, "GET", "/announcements", nil, viewer), 403, "Forbidden")
	e2ekit.Expect(t, call(t, "POST", "/announcements", map[string]any{"text": "x"}, viewer), 403, "Forbidden")
	key := "e2e-key-" + itoa(time.Now().UnixNano())
	e2ekit.Expect(t, call(t, "POST", "/announcements", map[string]any{"text": "", "idempotency_key": key}, operator), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "POST", "/announcements", map[string]any{"text": strings.Repeat("a", 501), "idempotency_key": key}, operator), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "POST", "/announcements", map[string]any{"text": "no key"}, operator), 400, "InvalidRequest")

	text := "e2e notice " + itoa(time.Now().UnixNano())
	starts := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	body := map[string]any{"text": text, "sort": 3, "starts_at": starts, "idempotency_key": key}
	r := call(t, "POST", "/announcements", body, operator)
	e2ekit.Expect(t, r, 201, "")
	var a announcement
	r.Into(t, &a)
	// a retry with the key gets the same announcement, recorded once; the
	// key with other text is a conflict
	r = call(t, "POST", "/announcements", body, operator)
	e2ekit.Expect(t, r, 201, "")
	var again announcement
	r.Into(t, &again)
	if again.ID != a.ID {
		t.Fatalf("retry made another announcement: %s vs %s", again.ID, a.ID)
	}
	e2ekit.Expect(t, call(t, "POST", "/announcements", map[string]any{"text": text + "?", "idempotency_key": key}, operator), 409, "Conflict")
	if a.ID == "" || a.Text != text || a.Sort != 3 || a.StartsAt == nil || !a.StartsAt.Equal(starts) ||
		a.EndsAt != nil || a.Operator != "admin:"+operator.ID {
		t.Fatalf("created: %s", r.Raw)
	}
	t.Cleanup(func() { call(t, "DELETE", "/announcements/"+a.ID, nil, operator) })

	// the lobby shows it while it runs
	lobby := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/lobby", nil, e2ekit.Bearer(e2ekit.NewPlayer(t, "adm-notice").Access))
	e2ekit.Expect(t, lobby, 200, "")
	if !strings.Contains(string(lobby.Raw), text) {
		t.Fatalf("lobby without the announcement: %s", lobby.Raw)
	}

	r = call(t, "PUT", "/announcements/"+a.ID, map[string]any{"text": text + "!", "sort": 1}, operator)
	e2ekit.Expect(t, r, 200, "")
	r = call(t, "GET", "/announcements", nil, operator)
	e2ekit.Expect(t, r, 200, "")
	var list []announcement
	r.Into(t, &list)
	found := false
	for _, x := range list {
		if x.ID == a.ID {
			found = x.Text == text+"!" && x.Sort == 1 && x.StartsAt == nil
		}
	}
	if !found {
		t.Fatalf("after update: %s", r.Raw)
	}
	e2ekit.Expect(t, call(t, "PUT", "/announcements/999999999", map[string]any{"text": "x"}, operator), 404, "")

	e2ekit.Expect(t, call(t, "DELETE", "/announcements/"+a.ID, nil, operator), 200, "")
	e2ekit.Expect(t, call(t, "DELETE", "/announcements/"+a.ID, nil, operator), 404, "")
	for _, action := range []string{"announcement.create", "announcement.update", "announcement.delete"} {
		if logs := auditsOf(t, action, "announcement", a.ID); len(logs) != 1 || logs[0].AdminID != operator.ID {
			t.Fatalf("%s audit: %+v", action, logs)
		}
	}

	// a delete whose entry was lost is recorded on the retry
	r = call(t, "POST", "/announcements", map[string]any{"text": text + " lost", "idempotency_key": key + "-2"}, operator)
	e2ekit.Expect(t, r, 201, "")
	var lost announcement
	r.Into(t, &lost)
	e2ekit.Expect(t, e2ekit.Call(t, "DELETE", e2ekit.PlatformURL+"/internal/v1/announcements/"+lost.ID, nil, e2ekit.Internal(t)), 200, "")
	e2ekit.Expect(t, call(t, "DELETE", "/announcements/"+lost.ID, nil, operator), 200, "")
	if logs := auditsOf(t, "announcement.delete", "announcement", lost.ID); len(logs) != 1 ||
		string(logs[0].After) != `{"recorded_late":true}` || !strings.Contains(string(logs[0].Before), "lost") {
		t.Fatalf("late announcement.delete: %+v", logs)
	}
}
