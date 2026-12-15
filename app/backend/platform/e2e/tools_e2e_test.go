//go:build e2e

package e2e

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"slotdemo/pkg/e2ekit"
	"slotdemo/pkg/providercheck"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
	resp := e2ekit.Call(t, "PUT", url, map[string]any{"operator": "e2e-ops", "note": "conformance"},
		e2ekit.Internal(t))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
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
	resp := e2ekit.Call(t, "PUT", e2ekit.PlatformURL+"/internal/v1/games/"+s.game, map[string]any{
		"provider": s.prov.Code, "name": "E2E Game", "status": "hidden", "sort": 99, "launch_url": launchURL}, h)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	p := testPlayer(t)
	before := e2ekit.Balance(t, p)

	// players cannot open a hidden game; a test launch can, for test players only
	resp = e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/api/platform/v1/games/"+s.game+"/launch",
		nil, e2ekit.Bearer(p.Access))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
	real := e2ekit.NewPlayer(t, "platform")
	resp = testLaunch(t, s.game, real.ID)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/internal/v1/games/"+s.game+"/test-launch", // no operator
		map[string]any{"user_id": p.ID}, h)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	resp = testLaunch(t, s.game, "999999999999")
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
	resp = testLaunch(t, "no-such-game", p.ID)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
	r := testLaunch(t, s.game, p.ID)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var v struct {
		URL       string
		ExpiresIn int `json:"expires_in"`
	}
	r.Into(t, &v)
	assert.EqualValues(t, 3600, v.ExpiresIn, "a test launch lives")
	u, err := url.Parse(v.URL)
	require.NoError(t, err)

	got := check(t, providercheck.Config{PlatformURL: e2ekit.PlatformURL, Provider: s.prov.Code, Secret: s.prov.Secret,
		Game: s.game, LaunchToken: u.Query().Get("launch")})
	for name, res := range got {
		assert.NotEqual(t, providercheck.Fail, res.Status, "%s: %s", name, res.Detail)
		if strings.HasPrefix(name, "money:") {
			assert.NotEqual(t, providercheck.Skip, res.Status, "%s: %s", name, res.Detail)
		}
	}
	assert.EqualValues(t, before, e2ekit.Balance(t, p), "balance")
	before -= credit // the round below loses its bet

	// the redeem linked the test player to the provider; unlinking ends that,
	// but not while a round of the player's is open: it could not be paid
	unlink := e2ekit.PlatformURL + "/internal/v1/providers/" + s.prov.Code + "/players/" + p.ID
	resp = s.prov.Call(t, "GET", "/wallets/"+p.ID, nil)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	round := roundID()
	tx := func(txID string, extra map[string]any) map[string]any {
		m := map[string]any{"user_id": p.ID, "game_code": s.game, "round_id": round, "tx_id": round + txID}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	resp = s.prov.Call(t, "POST", "/rounds/debit", tx("-d", map[string]any{"amount": credit}))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "DELETE", unlink, nil, h)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	// a final credit (here of nothing: the bet lost) closes the round
	resp = s.prov.Call(t, "POST", "/rounds/credit", tx("-c", map[string]any{"amount": 0, "final": true}))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	assert.EqualValues(t, before, e2ekit.Balance(t, p), "balance after the lost round")
	resp = e2ekit.Call(t, "DELETE", unlink, nil, h)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = s.prov.Call(t, "GET", "/wallets/"+p.ID, nil)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
	resp = e2ekit.Call(t, "DELETE", unlink, nil, h)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)

	// a suspended provider's games are not launched, not even for a test
	resp = e2ekit.Call(t, "PUT", e2ekit.PlatformURL+"/internal/v1/providers/"+s.prov.Code,
		map[string]any{"name": "E2E Provider", "status": "suspended"}, h)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = testLaunch(t, s.game, p.ID)
	require.Equal(t, 503, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Maintenance", resp.Error.Code)
}

// Slot Demo's own game passes the checks a provider's callback endpoint
// must pass.
func TestGameCallbackConforms(t *testing.T) {
	sd := e2ekit.SlotDemo(t)
	got := check(t, providercheck.Config{PlatformURL: e2ekit.PlatformURL, Provider: sd.Code, Secret: sd.Secret,
		Game: game, CallbackURL: e2ekit.Env("GAME_URL", "http://localhost:8082") + "/callbacks/v1/balance"})
	for _, name := range []string{"credential", "clock", "game", "launch URL", "callback: signed", "callback: retried",
		"callback: bad signature", "callback: stale time", "callback: other provider"} {
		assert.Equal(t, providercheck.Pass, got[name].Status, "%s: %s", name, got[name].Detail)
	}
}
