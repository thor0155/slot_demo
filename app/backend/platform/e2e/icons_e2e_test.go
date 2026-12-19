//go:build e2e

package e2e

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"

	"slotdemo/pkg/e2ekit"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pngIcon is a w x h PNG; shade tells icons of one size apart.
func pngIcon(t *testing.T, w, h int, shade uint8) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	m.Set(0, 0, color.RGBA{shade, 0, 0, 255})
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, m))
	return b.Bytes()
}

type iconGame struct {
	IconURL *string `json:"icon_url"`
}

func putIcon(t *testing.T, p e2ekit.Provider, game string, data []byte) e2ekit.Resp {
	t.Helper()
	return p.Call(t, "PUT", "/games/"+game+"/icon", data)
}

func lobbyIcon(t *testing.T, pl e2ekit.Player, code string) *string {
	t.Helper()
	r := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/lobby", nil, e2ekit.Bearer(pl.Access))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var l struct {
		Games []struct {
			Code    string  `json:"code"`
			IconURL *string `json:"icon_url"`
		} `json:"games"`
	}
	r.Into(t, &l)
	for _, g := range l.Games {
		if g.Code == code {
			return g.IconURL
		}
	}
	t.Fatalf("game %s not in the lobby", code)
	return nil
}

func getIcon(t *testing.T, path string, h map[string]string) (fetched, []byte) {
	t.Helper()
	req, _ := http.NewRequest("GET", e2ekit.PlatformURL+path, nil)
	for k, v := range h {
		req.Header.Set(k, v)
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

// A provider uploads its game's icon; the lobby gives its path and anyone
// can fetch it there, cached for good at that version.
func TestGameIcon(t *testing.T) {
	p := e2ekit.NewProvider(t)
	game := p.AddGame(t, "https://example.test/play")
	pl := e2ekit.NewPlayer(t, "icon")
	require.Nil(t, lobbyIcon(t, pl, game), "icon_url before any upload")

	icon := pngIcon(t, 256, 256, 1)
	r := putIcon(t, p, game, icon)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var v iconGame
	r.Into(t, &v)
	require.NotNil(t, v.IconURL, "icon_url: %s", r.Raw)
	require.Contains(t, *v.IconURL, "/games/"+game+"/icon?v=", "icon_url")
	path := *v.IconURL
	got := lobbyIcon(t, pl, game)
	require.NotNil(t, got, "lobby icon_url %v, want %s", got, path)
	require.EqualValues(t, path, *got, "lobby icon_url")

	res, body := getIcon(t, path, nil) // no access token: an <img> sends none
	require.Equal(t, 200, res.StatusCode, "GET %s", path)
	require.Equal(t, icon, body, "GET %s", path)
	for k, want := range map[string]string{
		"Content-Type":           "image/png",
		"Cache-Control":          "public, max-age=31536000, immutable",
		"X-Content-Type-Options": "nosniff",
	} {
		assert.EqualValues(t, want, res.Header.Get(k))
	}
	etag := res.Header.Get("ETag")
	res, _ = getIcon(t, path, map[string]string{"If-None-Match": etag})
	assert.EqualValues(t, 304, res.StatusCode, "If-None-Match")
	unversioned := path[:strings.Index(path, "?")]
	res, _ = getIcon(t, unversioned, nil)
	assert.Equal(t, "no-cache", res.Header.Get("Cache-Control"), "without v: Cache-Control")

	// a new icon is a new version
	resp := putIcon(t, p, game, pngIcon(t, 256, 256, 2))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	got = lobbyIcon(t, pl, game)
	require.NotNil(t, got, "lobby icon_url after a new icon")
	require.NotEqual(t, path, *got, "icon_url")
}

// Only square PNG, JPEG or WebP images within the limits are taken, and only
// for the provider's own games.
func TestGameIconRefusals(t *testing.T) {
	p := e2ekit.NewProvider(t)
	game := p.AddGame(t, "https://example.test/play")
	for name, data := range map[string][]byte{
		"svg":        []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"not square": pngIcon(t, 512, 256, 1),
		"too small":  pngIcon(t, 64, 64, 1),
		"empty":      {},
	} {
		t.Run(name, func(t *testing.T) {
			resp := putIcon(t, p, game, data)
			require.Equal(t, 400, resp.Status, "%s", resp.Raw)
		})
	}
	other := e2ekit.NewProvider(t)
	resp := putIcon(t, other, game, pngIcon(t, 256, 256, 1))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	resp = putIcon(t, p, "no-such-game", pngIcon(t, 256, 256, 1))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
}

// A hidden game's icon is not served: its art is not public before it is
// listed. Platform can set an icon too, through the internal API.
func TestGameIconHiddenAndInternal(t *testing.T) {
	p := e2ekit.NewProvider(t)
	game := p.AddGame(t, "https://example.test/play")
	g := games(t)
	set, err := g.SetGameIcon(ctx, &platformv1.SetGameIconRequest{Code: game, Image: pngIcon(t, 300, 300, 3)})
	require.NoError(t, err)
	iconURL := set.GetGame().GetIconUrl()
	require.NotEmpty(t, iconURL)
	res, _ := getIcon(t, iconURL, nil)
	require.EqualValues(t, 200, res.StatusCode, "listed")
	_, err = g.PutGame(ctx, &platformv1.PutGameRequest{Code: game, Provider: p.Code, Name: "E2E Game",
		Status: platformv1.GameStatus_GAME_STATUS_HIDDEN, Sort: 99, LaunchUrl: "https://example.test/play"})
	require.NoError(t, err)
	res, _ = getIcon(t, iconURL, nil)
	require.EqualValues(t, 404, res.StatusCode, "hidden")
}
