//go:build e2e

package e2e

import (
	"strconv"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
	"slotdemo/pkg/providerapi"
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
	e2ekit.Expect(t, p.Call(t, "GET", "/games", nil), 200, "")

	now := time.Now()
	for name, h := range map[string]map[string]string{
		"no headers":      nil,
		"wrong secret":    headers(p.Code, p.Secret+"x", "GET", "/games", now),
		"unknown":         headers("no-such-provider", p.Secret, "GET", "/games", now),
		"stale":           headers(p.Code, p.Secret, "GET", "/games", now.Add(-10*time.Minute)),
		"other path":      headers(p.Code, p.Secret, "GET", "/games?x=1", now),
		"the slot secret": headers(p.Code, e2ekit.SlotDemo(t).Secret, "GET", "/games", now),
	} {
		if r := signedCall(t, "GET", "/games", nil, h); r.Status != 401 || r.Error.Code != "Unauthorized" {
			t.Errorf("%s: %d %s", name, r.Status, r.Raw)
		}
	}
	// a body other than the signed one
	h := headers(p.Code, p.Secret, "PUT", "/games/e2e-x", now)
	e2ekit.Expect(t, signedCall(t, "PUT", "/games/e2e-x", map[string]any{"name": "x", "launch_url": launchURL}, h), 401, "Unauthorized")

	// a new secret replaces the old one at once
	r := e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/internal/v1/providers/"+p.Code+"/secret", nil, e2ekit.Internal(t))
	e2ekit.Expect(t, r, 200, "")
	var fresh struct{ Secret string }
	r.Into(t, &fresh)
	e2ekit.Expect(t, p.Call(t, "GET", "/games", nil), 401, "Unauthorized")
	p.Secret = fresh.Secret
	e2ekit.Expect(t, p.Call(t, "GET", "/games", nil), 200, "")

	// an imported secret must be long enough
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/internal/v1/providers/"+p.Code+"/secret",
		map[string]any{"secret": "short"}, e2ekit.Internal(t)), 400, "InvalidRequest")
}

// A provider reaches its own games only, and only players who opened one.
func TestProviderScope(t *testing.T) {
	a, b := newStage(t), newStage(t)
	p := a.player(t) // opened a's game
	q := e2ekit.NewPlayer(t, "platform")

	// b cannot play on a's game, even for a player b was sent
	b.prov.Launch(t, p, b.game)
	body := a.settleBody(p, roundID(), credit, 0)
	e2ekit.Expect(t, b.settle(t, body), 404, "NotFound")
	e2ekit.Expect(t, b.roundCall(t, "debit", a.debitBody(p, roundID(), txID("d"), credit)), 404, "NotFound")
	e2ekit.Expect(t, a.settle(t, body), 200, "")

	// a cannot reach a player who never opened its games
	e2ekit.Expect(t, a.settle(t, a.settleBody(q, roundID(), credit, 0)), 404, "NotFound")
	e2ekit.Expect(t, a.prov.Call(t, "GET", "/wallets/"+q.ID, nil), 404, "NotFound")
	r := a.prov.Call(t, "GET", "/wallets/"+p.ID, nil)
	e2ekit.Expect(t, r, 200, "")
	var w wallet
	r.Into(t, &w)
	if w.Balance != signupBonus-credit {
		t.Fatalf("wallet %+v", w)
	}

	// a launch token of a's game is refused to b, and used up
	_, token := launchToken(t, q, a.game, nil)
	e2ekit.Expect(t, b.redeem(t, token), 401, "InvalidToken")
	e2ekit.Expect(t, a.redeem(t, token), 401, "InvalidToken")
	e2ekit.Expect(t, b.prov.Call(t, "GET", "/wallets/"+q.ID, nil), 404, "NotFound")
}

// A provider registers its own games; the platform decides when they are
// listed.
func TestProviderGames(t *testing.T) {
	a, b := e2ekit.NewProvider(t), e2ekit.NewProvider(t)
	code := "e2e-reg" + strconv.FormatInt(time.Now().UnixNano()%1e9, 10)
	r := a.Call(t, "PUT", "/games/"+code, map[string]any{"name": "Reg", "launch_url": "https://a.example/play"})
	e2ekit.Expect(t, r, 200, "")
	var g struct{ Code, Name, Status string }
	r.Into(t, &g)
	if g.Status != "hidden" {
		t.Fatalf("a new game is hidden until listed: %+v", g)
	}
	pl := e2ekit.NewPlayer(t, "platform")
	if _, ok := getLobby(t, pl).game(code); ok {
		t.Fatalf("hidden game listed")
	}

	// listing is the platform's; the provider's update keeps the status
	e2ekit.Expect(t, internalCall(t, "PUT", "/games/"+code, map[string]any{"provider": a.Code, "name": "Reg",
		"status": "active", "launch_url": "https://a.example/play"}), 200, "")
	e2ekit.Expect(t, a.Call(t, "PUT", "/games/"+code, map[string]any{"name": "Reg 2", "launch_url": "https://a.example/v2"}), 200, "")
	r = a.Call(t, "GET", "/games", nil)
	e2ekit.Expect(t, r, 200, "")
	var mine []struct {
		Code, Name, Status string
		LaunchURL          string `json:"launch_url"`
	}
	r.Into(t, &mine)
	if len(mine) != 1 || mine[0].Name != "Reg 2" || mine[0].Status != "active" || mine[0].LaunchURL != "https://a.example/v2" {
		t.Fatalf("a's games %+v", mine)
	}

	// another provider cannot take the code, nor see a's games
	e2ekit.Expect(t, b.Call(t, "PUT", "/games/"+code, map[string]any{"name": "Mine", "launch_url": "https://b.example"}), 409, "Conflict")
	e2ekit.Expect(t, internalCall(t, "PUT", "/games/"+code, map[string]any{"provider": b.Code, "name": "Mine", "status": "active"}), 409, "Conflict")
	r = b.Call(t, "GET", "/games", nil)
	e2ekit.Expect(t, r, 200, "")
	if string(r.Data) != "[]" {
		t.Fatalf("b sees %s", r.Data)
	}
	e2ekit.Expect(t, a.Call(t, "PUT", "/games/"+code, map[string]any{"name": "Reg", "launch_url": "ftp://x"}), 400, "InvalidRequest")

	// a provider with games cannot be removed
	e2ekit.Expect(t, internalCall(t, "DELETE", "/providers/"+a.Code, nil), 409, "Conflict")
}

// A suspended provider's calls are refused and its games cannot be opened;
// they stay listed.
func TestProviderSuspended(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	put := func(status string) {
		e2ekit.Expect(t, internalCall(t, "PUT", "/providers/"+s.prov.Code, map[string]any{"name": "E2E Provider", "status": status}), 200, "")
	}
	put("suspended")
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, roundID(), credit, 0)), 401, "Unauthorized")
	e2ekit.Expect(t, launchGame(t, p, s.game, nil), 503, "Maintenance")
	if st, ok := getLobby(t, p).game(s.game); !ok || st != "active" {
		t.Fatalf("suspended provider's game: listed %v, status %q", ok, st)
	}
	put("active")
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, roundID(), credit, 0)), 200, "")

	r := internalCall(t, "GET", "/providers", nil)
	e2ekit.Expect(t, r, 200, "")
	var list []struct {
		Code      string `json:"code"`
		HasSecret bool   `json:"has_secret"`
		Secret    string `json:"secret"`
	}
	r.Into(t, &list)
	found := false
	for _, v := range list {
		if v.Code == s.prov.Code {
			found = v.HasSecret && v.Secret == ""
		}
	}
	if !found {
		t.Fatalf("providers %s", r.Raw)
	}
}
