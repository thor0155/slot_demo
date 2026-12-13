//go:build e2e

package e2e

import (
	"context"
	"net/url"
	"testing"

	"slotdemo/pkg/e2ekit"
	"slotdemo/pkg/providercheck"
)

func testLaunch(t *testing.T, game, user string) e2ekit.Resp {
	t.Helper()
	return e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/internal/v1/games/"+game+"/test-launch",
		map[string]any{"user_id": user}, e2ekit.Internal(t))
}

func check(t *testing.T, cfg providercheck.Config) map[string]providercheck.Result {
	t.Helper()
	out := map[string]providercheck.Result{}
	for _, r := range providercheck.Run(context.Background(), cfg) {
		t.Logf("%s %s: %s", r.Status, r.Name, r.Detail)
		out[r.Name] = r
	}
	return out
}

// A provider tests its game before it is listed: an admin issues a test
// launch, and the conformance checker walks through the money calls with
// it. The test player's balance ends where it started.
func TestConformanceBeforeListing(t *testing.T) {
	s := newStage(t)
	h := e2ekit.Internal(t)
	e2ekit.Expect(t, e2ekit.Call(t, "PUT", e2ekit.PlatformURL+"/internal/v1/games/"+s.game, map[string]any{
		"provider": s.prov.Code, "name": "E2E Game", "status": "hidden", "sort": 99, "launch_url": launchURL}, h), 200, "")
	p := e2ekit.NewPlayer(t, "platform")
	before := e2ekit.Balance(t, p)

	// players cannot open a hidden game; a test launch can
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/api/platform/v1/games/"+s.game+"/launch",
		nil, e2ekit.Bearer(p.Access)), 404, "NotFound")
	e2ekit.Expect(t, testLaunch(t, s.game, "999999999999"), 404, "NotFound")
	e2ekit.Expect(t, testLaunch(t, "no-such-game", p.ID), 404, "NotFound")
	r := testLaunch(t, s.game, p.ID)
	e2ekit.Expect(t, r, 200, "")
	var v struct {
		URL       string
		ExpiresIn int `json:"expires_in"`
	}
	r.Into(t, &v)
	if v.ExpiresIn != 3600 {
		t.Errorf("a test launch lives %ds, want an hour", v.ExpiresIn)
	}
	u, err := url.Parse(v.URL)
	if err != nil {
		t.Fatal(err)
	}

	got := check(t, providercheck.Config{PlatformURL: e2ekit.PlatformURL, Provider: s.prov.Code, Secret: s.prov.Secret,
		Game: s.game, LaunchToken: u.Query().Get("launch")})
	for name, res := range got {
		if res.Status == providercheck.Fail || (res.Status == providercheck.Skip && name[:6] == "money:") {
			t.Errorf("%s: %s %s", name, res.Status, res.Detail)
		}
	}
	if after := e2ekit.Balance(t, p); after != before {
		t.Errorf("balance %d after the walkthrough, %d before", after, before)
	}

	// a suspended provider's games are not launched, not even for a test
	e2ekit.Expect(t, e2ekit.Call(t, "PUT", e2ekit.PlatformURL+"/internal/v1/providers/"+s.prov.Code,
		map[string]any{"name": "E2E Provider", "status": "suspended"}, h), 200, "")
	e2ekit.Expect(t, testLaunch(t, s.game, p.ID), 503, "Maintenance")
}

// Slot Demo's own game passes the checks a provider's callback endpoint
// must pass.
func TestGameCallbackConforms(t *testing.T) {
	sd := e2ekit.SlotDemo(t)
	got := check(t, providercheck.Config{PlatformURL: e2ekit.PlatformURL, Provider: sd.Code, Secret: sd.Secret,
		Game: game, CallbackURL: e2ekit.Env("GAME_URL", "http://localhost:8082") + "/callbacks/v1/balance"})
	for _, name := range []string{"credential", "clock", "game", "launch URL", "callback: signed", "callback: retried",
		"callback: bad signature", "callback: stale time", "callback: other provider"} {
		if got[name].Status != providercheck.Pass {
			t.Errorf("%s: %s %s", name, got[name].Status, got[name].Detail)
		}
	}
}
