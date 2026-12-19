//go:build e2e

package e2e

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"slotdemo/pkg/e2ekit"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"
	"slotdemo/pkg/providercheck"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/errorx"
	"google.golang.org/grpc/codes"
)

func testLaunch(t *testing.T, game string, user uint64) (*platformv1.TestLaunchResponse, error) {
	t.Helper()
	return games(t).TestLaunch(ctx, &platformv1.TestLaunchRequest{Code: game, UserId: user, Operator: "e2e-ops"})
}

// testPlayer signs up a player kept for testing, removed afterwards.
func testPlayer(t *testing.T) e2ekit.Player {
	t.Helper()
	p := e2ekit.NewPlayer(t, "platform")
	pv, uid := providers(t), e2ekit.UserID(t, p.ID)
	_, err := pv.PutTestPlayer(ctx, &platformv1.PutTestPlayerRequest{UserId: uid, Operator: "e2e-ops", Note: "conformance"})
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = pv.DeleteTestPlayer(ctx, &platformv1.DeleteTestPlayerRequest{UserId: uid}) })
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
	_, err := games(t).PutGame(ctx, &platformv1.PutGameRequest{Code: s.game, Provider: s.prov.Code, Name: "E2E Game",
		Status: platformv1.GameStatus_GAME_STATUS_HIDDEN, Sort: 99, LaunchUrl: launchURL})
	require.NoError(t, err)
	p := testPlayer(t)
	uid := e2ekit.UserID(t, p.ID)
	before := e2ekit.Balance(t, p)

	// players cannot open a hidden game; a test launch can, for test players only
	resp := e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/api/platform/v1/games/"+s.game+"/launch",
		nil, e2ekit.Bearer(p.Access))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
	real := e2ekit.NewPlayer(t, "platform")
	_, err = testLaunch(t, s.game, e2ekit.UserID(t, real.ID))
	requireRefused(t, err, codes.PermissionDenied, errorx.ErrorCodeForbidden)
	_, err = games(t).TestLaunch(ctx, &platformv1.TestLaunchRequest{Code: s.game, UserId: uid}) // no operator
	requireRefused(t, err, codes.InvalidArgument, errorx.ErrorCodeInvalidRequest)
	_, err = testLaunch(t, s.game, 999999999999)
	requireRefused(t, err, codes.PermissionDenied, errorx.ErrorCodeForbidden)
	_, err = testLaunch(t, "no-such-game", uid)
	requireRefused(t, err, codes.NotFound, errorx.ErrorCodeNotFound)
	v, err := testLaunch(t, s.game, uid)
	require.NoError(t, err)
	assert.EqualValues(t, 3600, v.GetExpiresIn(), "a test launch lives")
	u, err := url.Parse(v.GetUrl())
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
	pv := providers(t)
	unlink := func() error {
		_, err := pv.UnlinkPlayer(ctx, &platformv1.UnlinkPlayerRequest{Code: s.prov.Code, UserId: uid})
		return err
	}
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
	requireRefused(t, unlink(), codes.FailedPrecondition, errorx.ErrorCodeConflict)
	// a final credit (here of nothing: the bet lost) closes the round
	resp = s.prov.Call(t, "POST", "/rounds/credit", tx("-c", map[string]any{"amount": 0, "final": true}))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	assert.EqualValues(t, before, e2ekit.Balance(t, p), "balance after the lost round")
	require.NoError(t, unlink())
	resp = s.prov.Call(t, "GET", "/wallets/"+p.ID, nil)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
	requireRefused(t, unlink(), codes.NotFound, errorx.ErrorCodeNotFound)

	// a suspended provider's games are not launched, not even for a test
	_, err = pv.PutProvider(ctx, &platformv1.PutProviderRequest{Code: s.prov.Code, Name: "E2E Provider",
		Status: platformv1.ProviderStatus_PROVIDER_STATUS_SUSPENDED})
	require.NoError(t, err)
	_, err = testLaunch(t, s.game, uid)
	requireRefused(t, err, codes.FailedPrecondition, "Maintenance")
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
