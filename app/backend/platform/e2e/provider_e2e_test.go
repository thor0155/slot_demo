//go:build e2e

package e2e

import (
	"strconv"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"
	"slotdemo/pkg/providerapi"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/errorx"
	"google.golang.org/grpc/codes"
)

// signedCall sends a provider API call with the headers given, to check
// what platform refuses.
func signedCall(t *testing.T, method, path string, body any, h map[string]string) e2ekit.Resp {
	t.Helper()
	return e2ekit.Call(t, method, e2ekit.PlatformURL+providerapi.PathPrefix+path, body, h)
}

func headers(code, secret, method, path string, at time.Time) map[string]string {
	ts := strconv.FormatInt(at.Unix(), 10)
	return map[string]string{
		providerapi.HeaderProvider:  code,
		providerapi.HeaderTimestamp: ts,
		providerapi.HeaderSignature: providerapi.Sign(secret, code, ts, method, providerapi.PathPrefix+path, nil),
	}
}

// Every provider API call is signed with the provider's own secret; any
// other call gets the same 401.
func TestProviderSignature(t *testing.T) {
	p := e2ekit.NewProvider(t)
	resp := p.Call(t, "GET", "/games", nil)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)

	now := time.Now()
	for name, h := range map[string]map[string]string{
		"no headers":      nil,
		"wrong secret":    headers(p.Code, p.Secret+"x", "GET", "/games", now),
		"unknown":         headers("no-such-provider", p.Secret, "GET", "/games", now),
		"stale":           headers(p.Code, p.Secret, "GET", "/games", now.Add(-10*time.Minute)),
		"other path":      headers(p.Code, p.Secret, "GET", "/games?x=1", now),
		"the slot secret": headers(p.Code, e2ekit.SlotDemo(t).Secret, "GET", "/games", now),
	} {
		r := signedCall(t, "GET", "/games", nil, h)
		assert.Equal(t, 401, r.Status, "%s: %s", name, r.Raw)
		assert.Equal(t, "Unauthorized", r.Error.Code, "%s: %s", name, r.Raw)
	}
	// a body other than the signed one
	h := headers(p.Code, p.Secret, "PUT", "/games/e2e-x", now)
	resp = signedCall(t, "PUT", "/games/e2e-x", map[string]any{"name": "x", "launch_url": launchURL}, h)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Unauthorized", resp.Error.Code)

	// a new secret replaces the old one at once
	pv := providers(t)
	fresh, err := pv.SetProviderSecret(ctx, &platformv1.SetProviderSecretRequest{Code: p.Code})
	require.NoError(t, err)
	resp = p.Call(t, "GET", "/games", nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Unauthorized", resp.Error.Code)
	p.Secret = fresh.GetSecret()
	resp = p.Call(t, "GET", "/games", nil)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)

	// an imported secret must be long enough
	_, err = pv.SetProviderSecret(ctx, &platformv1.SetProviderSecretRequest{Code: p.Code, Secret: "short"})
	requireRefused(t, err, codes.InvalidArgument, errorx.ErrorCodeInvalidRequest)
}

// A provider reaches its own games only, and only players who opened one.
func TestProviderScope(t *testing.T) {
	a, b := newStage(t), newStage(t)
	p := a.player(t) // opened a's game
	q := e2ekit.NewPlayer(t, "platform")

	// b cannot play on a's game, even for a player b was sent
	b.prov.Launch(t, p, b.game)
	body := a.settleBody(p, roundID(), credit, 0)
	resp := b.settle(t, body)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
	resp = b.roundCall(t, "debit", a.debitBody(p, roundID(), txID("d"), credit))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
	resp = a.settle(t, body)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)

	// a cannot reach a player who never opened its games
	resp = a.settle(t, a.settleBody(q, roundID(), credit, 0))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
	resp = a.prov.Call(t, "GET", "/wallets/"+q.ID, nil)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
	r := a.prov.Call(t, "GET", "/wallets/"+p.ID, nil)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var w wallet
	r.Into(t, &w)
	require.EqualValues(t, signupBonus-credit, w.Balance, "wallet")

	// a launch token of a's game is refused to b, and used up
	_, token := launchToken(t, q, a.game, nil)
	resp = b.redeem(t, token)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
	resp = a.redeem(t, token)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
	resp = b.prov.Call(t, "GET", "/wallets/"+q.ID, nil)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
}

// A provider registers its own games; the platform decides when they are
// listed.
func TestProviderGames(t *testing.T) {
	a, b := e2ekit.NewProvider(t), e2ekit.NewProvider(t)
	code := "e2e-reg" + strconv.FormatInt(time.Now().UnixNano()%1e9, 10)
	r := a.Call(t, "PUT", "/games/"+code, map[string]any{"name": "Reg", "launch_url": "https://a.example/play"})
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var g struct{ Code, Name, Status string }
	r.Into(t, &g)
	require.Equal(t, "hidden", g.Status, "a new game is hidden until listed")
	pl := e2ekit.NewPlayer(t, "platform")
	_, ok := getLobby(t, pl).game(code)
	require.False(t, ok, "hidden game listed")

	// listing is the platform's; the provider's update keeps the status
	g2 := games(t)
	_, err := g2.PutGame(ctx, &platformv1.PutGameRequest{Code: code, Provider: a.Code, Name: "Reg",
		Status: platformv1.GameStatus_GAME_STATUS_ACTIVE, LaunchUrl: "https://a.example/play"})
	require.NoError(t, err)
	resp := a.Call(t, "PUT", "/games/"+code, map[string]any{"name": "Reg 2", "launch_url": "https://a.example/v2"})
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	r = a.Call(t, "GET", "/games", nil)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var mine []struct {
		Code, Name, Status string
		LaunchURL          string `json:"launch_url"`
	}
	r.Into(t, &mine)
	require.Len(t, mine, 1, "a's games")
	require.Equal(t, "Reg 2", mine[0].Name, "a's games")
	require.Equal(t, "active", mine[0].Status, "a's games")
	require.Equal(t, "https://a.example/v2", mine[0].LaunchURL, "a's games")

	// another provider cannot take the code, nor see a's games
	resp = b.Call(t, "PUT", "/games/"+code, map[string]any{"name": "Mine", "launch_url": "https://b.example"})
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	_, err = g2.PutGame(ctx, &platformv1.PutGameRequest{Code: code, Provider: b.Code, Name: "Mine",
		Status: platformv1.GameStatus_GAME_STATUS_ACTIVE})
	requireRefused(t, err, codes.FailedPrecondition, errorx.ErrorCodeConflict)
	r = b.Call(t, "GET", "/games", nil)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.Equal(t, "[]", string(r.Data), "b sees")
	resp = a.Call(t, "PUT", "/games/"+code, map[string]any{"name": "Reg", "launch_url": "ftp://x"})
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)

	// a provider with games cannot be removed
	_, err = providers(t).DeleteProvider(ctx, &platformv1.DeleteProviderRequest{Code: a.Code})
	requireRefused(t, err, codes.FailedPrecondition, errorx.ErrorCodeConflict)
}

// A suspended provider's calls are refused and its games cannot be opened;
// they stay listed.
func TestProviderSuspended(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	pv := providers(t)
	put := func(status platformv1.ProviderStatus) {
		_, err := pv.PutProvider(ctx, &platformv1.PutProviderRequest{Code: s.prov.Code, Name: "E2E Provider", Status: status})
		require.NoError(t, err)
	}
	put(platformv1.ProviderStatus_PROVIDER_STATUS_SUSPENDED)
	resp := s.settle(t, s.settleBody(p, roundID(), credit, 0))
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Unauthorized", resp.Error.Code)
	resp = launchGame(t, p, s.game, nil)
	require.Equal(t, 503, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Maintenance", resp.Error.Code)
	st, ok := getLobby(t, p).game(s.game)
	require.True(t, ok, "suspended provider's game: listed %v, status %q", ok, st)
	require.Equal(t, "active", st, "suspended provider's game: listed")
	put(platformv1.ProviderStatus_PROVIDER_STATUS_ACTIVE)
	resp = s.settle(t, s.settleBody(p, roundID(), credit, 0))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)

	// the list says a provider has a secret, never what it is (Provider has
	// no secret field)
	list, err := pv.ListProviders(ctx, &platformv1.ListProvidersRequest{})
	require.NoError(t, err)
	found := false
	for _, v := range list.GetProviders() {
		found = found || v.GetCode() == s.prov.Code && v.GetHasSecret()
	}
	require.True(t, found, "providers: %v", list)
}
