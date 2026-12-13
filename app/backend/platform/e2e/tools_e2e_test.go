//go:build e2e

package e2e

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"slotdemo/pkg/e2ekit"
	"slotdemo/pkg/providercheck"
)

func testLaunch(t *testing.T, game, user string) e2ekit.Resp {
	t.Helper()
	return e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/internal/v1/games/"+game+"/test-launch",
		map[string]any{"user_id": user, "operator": "e2e-ops"}, e2ekit.Internal(t))
}

// testPlayer signs up a player kept for testing, removed afterwards.
func testPlayer(t *testing.T) e2ekit.Player {
	t.Helper()
	p := e2ekit.NewPlayer(t, "platform")
	url := e2ekit.PlatformURL + "/internal/v1/test-players/" + p.ID
	e2ekit.Expect(t, e2ekit.Call(t, "PUT", url, map[string]any{"operator": "e2e-ops", "note": "conformance"},
		e2ekit.Internal(t)), 200, "")
	t.Cleanup(func() { e2ekit.Call(t, "DELETE", url, nil, e2ekit.Internal(t)) })
	return p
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
	p := testPlayer(t)
	before := e2ekit.Balance(t, p)

	// players cannot open a hidden game; a test launch can, for test players only
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/api/platform/v1/games/"+s.game+"/launch",
		nil, e2ekit.Bearer(p.Access)), 404, "NotFound")
	real := e2ekit.NewPlayer(t, "platform")
	e2ekit.Expect(t, testLaunch(t, s.game, real.ID), 403, "Forbidden")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/internal/v1/games/"+s.game+"/test-launch",
		map[string]any{"user_id": p.ID}, h), 400, "") // no operator
	e2ekit.Expect(t, testLaunch(t, s.game, "999999999999"), 403, "Forbidden")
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
		if res.Status == providercheck.Fail || (res.Status == providercheck.Skip && strings.HasPrefix(name, "money:")) {
			t.Errorf("%s: %s %s", name, res.Status, res.Detail)
		}
	}
	if after := e2ekit.Balance(t, p); after != before {
		t.Errorf("balance %d after the walkthrough, %d before", after, before)
	}
	before -= credit // the round below loses its bet

	// the redeem linked the test player to the provider; unlinking ends that,
	// but not while a round of the player's is open: it could not be paid
	unlink := e2ekit.PlatformURL + "/internal/v1/providers/" + s.prov.Code + "/players/" + p.ID
	e2ekit.Expect(t, s.prov.Call(t, "GET", "/wallets/"+p.ID, nil), 200, "")
	round := roundID()
	tx := func(txID string, extra map[string]any) map[string]any {
		m := map[string]any{"user_id": p.ID, "game_code": s.game, "round_id": round, "tx_id": round + txID}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	e2ekit.Expect(t, s.prov.Call(t, "POST", "/rounds/debit", tx("-d", map[string]any{"amount": credit})), 200, "")
	e2ekit.Expect(t, e2ekit.Call(t, "DELETE", unlink, nil, h), 409, "Conflict")
	// a final credit (here of nothing: the bet lost) closes the round
	e2ekit.Expect(t, s.prov.Call(t, "POST", "/rounds/credit", tx("-c", map[string]any{"amount": 0, "final": true})), 200, "")
	e2ekit.Expect(t, e2ekit.Call(t, "DELETE", unlink, nil, h), 200, "")
	e2ekit.Expect(t, s.prov.Call(t, "GET", "/wallets/"+p.ID, nil), 404, "NotFound")
	e2ekit.Expect(t, e2ekit.Call(t, "DELETE", unlink, nil, h), 404, "NotFound")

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
