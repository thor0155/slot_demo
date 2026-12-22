//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/stretchr/testify/require"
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
	require.Equal(t, 200, r.Status, "%s", r.Raw)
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
	require.Equal(t, 200, r.Status, "%s", r.Raw)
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
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 256, 256))))
	return b.Bytes()
}

// getIcon fetches an icon from admin's public path, without a token.
func getIcon(t *testing.T, path, etag string) (fetched, []byte) {
	t.Helper()
	req, err := http.NewRequest("GET", strings.TrimSuffix(adminURL, "/api/admin/v1")+path, nil)
	require.NoError(t, err)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	res, err := e2ekit.HTTP.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return fetched{StatusCode: res.StatusCode, Header: res.Header}, b
}

// fetched is the status and headers of an answer whose body was read.
type fetched struct {
	StatusCode int
	Header     http.Header
}

func TestCatalogGames(t *testing.T) {
	p := e2ekit.NewProvider(t) // its cleanup removes the test's games
	viewer, operator := signedIn(t, "viewer"), signedIn(t, "operator")
	code := "e2e-adm" + itoa(time.Now().UnixNano()%1e12)
	path := "/games/" + code
	in := map[string]any{"provider": p.Code, "name": "Admin E2E", "status": "hidden", "sort": 7,
		"launch_url": "http://localhost:5173/", "reason": "new title"}

	resp := call(t, "GET", "/games", nil, viewer)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
	resp = call(t, "PUT", path, in, viewer)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
	resp = call(t, "GET", "/providers", nil, viewer)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)

	bad := map[string]any{"provider": p.Code, "name": "x", "status": "gone", "launch_url": "http://localhost/"}
	resp = call(t, "PUT", path, bad, operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	unknown := map[string]any{"provider": "no-such-provider", "name": "x", "status": "active", "launch_url": "http://localhost/"}
	r := call(t, "PUT", path, unknown, operator)
	require.True(t, r.Status >= 400 && r.Status < 500, "unknown provider: %s", r.Raw)

	r = call(t, "GET", "/providers", nil, operator)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.Contains(t, string(r.Raw), `"code":"`+p.Code+`"`, "providers: %s", r.Raw)

	in["create"] = true
	r = call(t, "PUT", path, in, operator)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	// adding it again is a conflict, not a silent replace
	resp = call(t, "PUT", path, map[string]any{"provider": p.Code, "name": "Other", "status": "active",
		"create": true}, operator)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "GameExists", resp.Error.Code)
	delete(in, "create")
	g := findGame(t, operator, code)
	require.NotNil(t, g, "game after put: %+v", g)
	require.Equal(t, "Admin E2E", g.Name, "game after put")
	require.Equal(t, "hidden", g.Status, "game after put")
	require.EqualValues(t, 7, g.Sort, "game after put")
	require.EqualValues(t, p.Code, g.Provider, "game after put")
	require.Nil(t, g.IconURL, "game after put: %+v", g)
	// a game never changes provider (platform refuses it)
	other := e2ekit.NewProvider(t)
	resp = call(t, "PUT", path, map[string]any{"provider": other.Code, "name": "Moved", "status": "active"}, operator)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	in["status"], in["reason"] = "active", "launch"
	resp = call(t, "PUT", path, in, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	logs := auditsOf(t, "game.put", "game", code)
	require.Len(t, logs, 2, "game.put audit")
	require.EqualValues(t, operator.ID, logs[0].AdminID, "game.put audit")
	require.Equal(t, "launch", logs[0].Reason, "game.put audit")
	require.Contains(t, string(logs[0].Before), `"status":"hidden"`, "game.put audit: %+v", logs)
	require.Contains(t, string(logs[0].After), `"status":"active"`, "game.put audit: %+v", logs)
	require.Equal(t, "null", string(logs[1].Before), "game.put audit")

	// the icon: an upload, then admin's public copy of platform's
	resp = call(t, "PUT", path+"/icon", []byte("not an image"), operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	icon := pngIcon(t)
	h := operator.auth()
	h["Content-Type"] = "image/png"
	resp = e2ekit.Call(t, "PUT", adminURL+path+"/icon", icon, h)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	g = findGame(t, operator, code)
	require.NotNil(t, g, "icon url: %+v", g)
	require.NotNil(t, g.IconURL, "icon url: %+v", g)
	require.True(t, strings.HasPrefix(*g.IconURL, "/api/admin/v1/games/"+code+"/icon?v="), "icon url: %+v", g)
	res, body := getIcon(t, *g.IconURL, "")
	require.EqualValues(t, 200, res.StatusCode, "icon")
	require.Equal(t, "image/png", res.Header.Get("Content-Type"), "icon")
	require.Equal(t, icon, body, "icon")
	if etag := res.Header.Get("ETag"); etag != "" {
		res, _ := getIcon(t, *g.IconURL, etag)
		require.EqualValues(t, 304, res.StatusCode, "icon with its etag")
	}
	res, _ = getIcon(t, "/api/admin/v1/games/no-such-game/icon", "")
	require.EqualValues(t, 404, res.StatusCode, "missing icon")
	logs = auditsOf(t, "game.icon", "game", code)
	require.Len(t, logs, 1, "game.icon audit: %+v", logs)
	require.Contains(t, string(logs[0].After), `"bytes":`, "game.icon audit: %+v", logs)

	resp = call(t, "DELETE", path, nil, viewer)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
	resp = call(t, "DELETE", path, map[string]any{"reason": "retired"}, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	require.Nil(t, findGame(t, operator, code), "the game is still listed")
	resp = call(t, "DELETE", path, nil, operator)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	logs = auditsOf(t, "game.delete", "game", code)
	require.Len(t, logs, 1, "game.delete audit")
	require.Equal(t, "retired", logs[0].Reason, "game.delete audit")
	require.Contains(t, string(logs[0].Before), `"name":"Admin E2E"`, "game.delete audit: %+v", logs)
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
	_, err := e2ekit.PlatformGames(t).PutGame(context.Background(), &platformv1.PutGameRequest{Code: code, Provider: p.Code,
		Name: "Late", Status: platformv1.GameStatus_GAME_STATUS_HIDDEN, Sort: 3, LaunchUrl: "http://localhost:5173/"})
	require.NoError(t, err)

	// other fields: the code is taken
	resp := call(t, "PUT", path, map[string]any{"provider": p.Code, "name": "Other", "status": "hidden", "sort": 3,
		"launch_url": "http://localhost:5173/", "create": true}, operator)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "GameExists", resp.Error.Code)
	add := map[string]any{"create": true, "reason": "retry"}
	for k, v := range in {
		add[k] = v
	}
	resp = call(t, "PUT", path, add, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	logs := auditsOf(t, "game.put", "game", code)
	require.Len(t, logs, 1, "late game.put")
	require.Equal(t, "retry", logs[0].Reason, "late game.put")
	require.Equal(t, "null", string(logs[0].Before), "late game.put")
	require.Contains(t, string(logs[0].After), `"recorded_late":true`, "late game.put: %+v", logs)
	require.Contains(t, string(logs[0].After), `"name":"Late"`, "late game.put: %+v", logs)
	// recorded once: another add is a conflict now
	resp = call(t, "PUT", path, add, operator)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "GameExists", resp.Error.Code)
}

// A delete whose entry was lost (platform removed the game, the audit
// insert failed): the retry finds the game gone and records it then.
func TestCatalogDeleteRetryRecordsALostEntry(t *testing.T) {
	p := e2ekit.NewProvider(t)
	operator := signedIn(t, "operator")
	code := p.AddGame(t, "http://localhost:5173/")
	path := "/games/" + code
	resp := call(t, "PUT", path, map[string]any{"provider": p.Code, "name": "Lost", "status": "active"}, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	// the first attempt's effect, without its entry
	_, err := e2ekit.PlatformGames(t).DeleteGame(context.Background(), &platformv1.DeleteGameRequest{Code: code})
	require.NoError(t, err)

	resp = call(t, "DELETE", path, map[string]any{"reason": "retry"}, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	logs := auditsOf(t, "game.delete", "game", code)
	require.Len(t, logs, 1, "game.delete audit")
	require.Equal(t, "retry", logs[0].Reason, "game.delete audit")
	require.Equal(t, `{"recorded_late":true}`, string(logs[0].After), "game.delete audit")
	require.Contains(t, string(logs[0].Before), `"name":"Lost"`, "game.delete audit: %+v", logs)
	// recorded once; a code never seen is simply not found
	resp = call(t, "DELETE", path, nil, operator)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	resp = call(t, "DELETE", "/games/e2e-never-"+itoa(time.Now().UnixNano()%1e9), nil, operator)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
}

func TestAnnouncements(t *testing.T) {
	viewer, operator := signedIn(t, "viewer"), signedIn(t, "operator")
	resp := call(t, "GET", "/announcements", nil, viewer)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
	resp = call(t, "POST", "/announcements", map[string]any{"text": "x"}, viewer)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
	key := "e2e-key-" + itoa(time.Now().UnixNano())
	resp = call(t, "POST", "/announcements", map[string]any{"text": "", "idempotency_key": key}, operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = call(t, "POST", "/announcements", map[string]any{"text": strings.Repeat("a", 501), "idempotency_key": key}, operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = call(t, "POST", "/announcements", map[string]any{"text": "no key"}, operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)

	text := "e2e notice " + itoa(time.Now().UnixNano())
	starts := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	body := map[string]any{"text": text, "sort": 3, "starts_at": starts, "idempotency_key": key}
	r := call(t, "POST", "/announcements", body, operator)
	require.Equal(t, 201, r.Status, "%s", r.Raw)
	var a announcement
	r.Into(t, &a)
	// a retry with the key gets the same announcement, recorded once; the
	// key with other text is a conflict
	r = call(t, "POST", "/announcements", body, operator)
	require.Equal(t, 201, r.Status, "%s", r.Raw)
	var again announcement
	r.Into(t, &again)
	require.EqualValues(t, a.ID, again.ID, "retry made another announcement")
	resp = call(t, "POST", "/announcements", map[string]any{"text": text + "?", "idempotency_key": key}, operator)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	require.NotEmpty(t, a.ID, "created: %s", r.Raw)
	require.EqualValues(t, text, a.Text, "created: %s", r.Raw)
	require.EqualValues(t, 3, a.Sort, "created: %s", r.Raw)
	require.NotNil(t, a.StartsAt, "created: %s", r.Raw)
	require.WithinDuration(t, starts, *a.StartsAt, 0, "created: %s", r.Raw)
	require.Nil(t, a.EndsAt, "created: %s", r.Raw)
	require.Equal(t, "admin:"+operator.ID, a.Operator, "created: %s", r.Raw)
	t.Cleanup(func() { call(t, "DELETE", "/announcements/"+a.ID, nil, operator) })

	// the lobby shows it while it runs
	lobby := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/lobby", nil, e2ekit.Bearer(e2ekit.NewPlayer(t, "adm-notice").Access))
	require.Equal(t, 200, lobby.Status, "%s", lobby.Raw)
	require.Contains(t, string(lobby.Raw), text, "lobby without the announcement: %s", lobby.Raw)

	r = call(t, "PUT", "/announcements/"+a.ID, map[string]any{"text": text + "!", "sort": 1}, operator)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	r = call(t, "GET", "/announcements", nil, operator)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var list []announcement
	r.Into(t, &list)
	found := false
	for _, x := range list {
		if x.ID == a.ID {
			found = x.Text == text+"!" && x.Sort == 1 && x.StartsAt == nil
		}
	}
	require.True(t, found, "after update: %s", r.Raw)
	resp = call(t, "PUT", "/announcements/999999999", map[string]any{"text": "x"}, operator)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)

	resp = call(t, "DELETE", "/announcements/"+a.ID, nil, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = call(t, "DELETE", "/announcements/"+a.ID, nil, operator)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	for _, action := range []string{"announcement.create", "announcement.update", "announcement.delete"} {
		logs := auditsOf(t, action, "announcement", a.ID)
		require.Len(t, logs, 1, "%s audit", action)
		require.Equal(t, operator.ID, logs[0].AdminID, "%s audit", action)
	}

	// a delete whose entry was lost is recorded on the retry
	r = call(t, "POST", "/announcements", map[string]any{"text": text + " lost", "idempotency_key": key + "-2"}, operator)
	require.Equal(t, 201, r.Status, "%s", r.Raw)
	var lost announcement
	r.Into(t, &lost)
	lostID, err := strconv.ParseUint(lost.ID, 10, 64)
	require.NoError(t, err)
	_, err = platformv1.NewAnnouncementServiceClient(e2ekit.Platform(t)).DeleteAnnouncement(context.Background(),
		&platformv1.DeleteAnnouncementRequest{Id: lostID})
	require.NoError(t, err)
	resp = call(t, "DELETE", "/announcements/"+lost.ID, nil, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	logs := auditsOf(t, "announcement.delete", "announcement", lost.ID)
	require.Len(t, logs, 1, "late announcement.delete")
	require.Equal(t, `{"recorded_late":true}`, string(logs[0].After), "late announcement.delete")
	require.Contains(t, string(logs[0].Before), "lost", "late announcement.delete: %+v", logs)
}
