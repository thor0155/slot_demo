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
)

// pngIcon is a w x h PNG; shade tells icons of one size apart.
func pngIcon(t *testing.T, w, h int, shade uint8) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	m.Set(0, 0, color.RGBA{shade, 0, 0, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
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
	e2ekit.Expect(t, r, 200, "")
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

func getIcon(t *testing.T, path string, h map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, _ := http.NewRequest("GET", e2ekit.PlatformURL+path, nil)
	for k, v := range h {
		req.Header.Set(k, v)
	}
	res, err := e2ekit.HTTP.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, b
}

// A provider uploads its game's icon; the lobby gives its path and anyone
// can fetch it there, cached for good at that version.
func TestGameIcon(t *testing.T) {
	p := e2ekit.NewProvider(t)
	game := p.AddGame(t, "https://example.test/play")
	pl := e2ekit.NewPlayer(t, "icon")
	if got := lobbyIcon(t, pl, game); got != nil {
		t.Fatalf("icon_url %q before any upload, want null", *got)
	}

	icon := pngIcon(t, 256, 256, 1)
	r := putIcon(t, p, game, icon)
	e2ekit.Expect(t, r, 200, "")
	var v iconGame
	r.Into(t, &v)
	if v.IconURL == nil || !strings.Contains(*v.IconURL, "/games/"+game+"/icon?v=") {
		t.Fatalf("icon_url %v", v.IconURL)
	}
	path := *v.IconURL
	if got := lobbyIcon(t, pl, game); got == nil || *got != path {
		t.Fatalf("lobby icon_url %v, want %s", got, path)
	}

	res, body := getIcon(t, path, nil) // no access token: an <img> sends none
	if res.StatusCode != 200 || !bytes.Equal(body, icon) {
		t.Fatalf("GET %s: %d, %d bytes", path, res.StatusCode, len(body))
	}
	for k, want := range map[string]string{
		"Content-Type":           "image/png",
		"Cache-Control":          "public, max-age=31536000, immutable",
		"X-Content-Type-Options": "nosniff",
	} {
		if got := res.Header.Get(k); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
	etag := res.Header.Get("ETag")
	if res, _ := getIcon(t, path, map[string]string{"If-None-Match": etag}); res.StatusCode != 304 {
		t.Errorf("If-None-Match: %d, want 304", res.StatusCode)
	}
	unversioned := path[:strings.Index(path, "?")]
	if res, _ := getIcon(t, unversioned, nil); res.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("without v: Cache-Control %q, want no-cache", res.Header.Get("Cache-Control"))
	}

	// a new icon is a new version
	e2ekit.Expect(t, putIcon(t, p, game, pngIcon(t, 256, 256, 2)), 200, "")
	if got := lobbyIcon(t, pl, game); got == nil || *got == path {
		t.Fatalf("icon_url %v after a new icon, want a new version", got)
	}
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
			e2ekit.Expect(t, putIcon(t, p, game, data), 400, "")
		})
	}
	other := e2ekit.NewProvider(t)
	e2ekit.Expect(t, putIcon(t, other, game, pngIcon(t, 256, 256, 1)), 404, "")
	e2ekit.Expect(t, putIcon(t, p, "no-such-game", pngIcon(t, 256, 256, 1)), 404, "")
}

// A hidden game's icon is not served: its art is not public before it is
// listed. Platform can set an icon too, through the internal API.
func TestGameIconHiddenAndInternal(t *testing.T) {
	p := e2ekit.NewProvider(t)
	game := p.AddGame(t, "https://example.test/play")
	r := internalCall(t, "PUT", "/games/"+game+"/icon", pngIcon(t, 300, 300, 3))
	e2ekit.Expect(t, r, 200, "")
	var v iconGame
	r.Into(t, &v)
	if res, _ := getIcon(t, *v.IconURL, nil); res.StatusCode != 200 {
		t.Fatalf("listed: %d, want 200", res.StatusCode)
	}
	e2ekit.Expect(t, internalCall(t, "PUT", "/games/"+game, map[string]any{"provider": p.Code, "name": "E2E Game",
		"status": "hidden", "sort": 99, "launch_url": "https://example.test/play"}), 200, "")
	if res, _ := getIcon(t, *v.IconURL, nil); res.StatusCode != 404 {
		t.Fatalf("hidden: %d, want 404", res.StatusCode)
	}
}
