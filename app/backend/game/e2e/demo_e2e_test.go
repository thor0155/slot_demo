//go:build e2e

package e2e

import (
	"net/url"
	"strings"
	"testing"

	"slotdemo/pkg/e2ekit"

	"github.com/stretchr/testify/require"
)

// demoSession asks platform for a demo launch, with no sign-in, as the
// platform site does for a visitor, and starts its game session.
func demoSession(t *testing.T) gameSession {
	t.Helper()
	r := e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/api/platform/v1/games/"+game+"/demo", map[string]any{"lang": "en"}, nil)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var v struct{ URL string }
	r.Into(t, &v)
	u, err := url.Parse(v.URL)
	require.NoError(t, err)
	resp := startSession(t, u.Query().Get("launch"))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	var s gameSession
	resp.Into(t, &s)
	return s
}

// Demo play: a session with no player, virtual credits of its own, spins that
// reach no wallet, and no bet history.
func TestDemoSession(t *testing.T) {
	s := demoSession(t)
	require.True(t, s.Demo, "session %+v", s)
	require.Empty(t, s.UserID, "session")
	require.Equal(t, game, s.GameCode, "session")

	// the game's rules, but no rounds: a demo session has none
	resp := e2ekit.Call(t, "GET", gameURL+"/api/game/v1/games/"+game, nil, e2ekit.Bearer(s.Token))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "GET", gameURL+"/api/game/v1/rounds", nil, e2ekit.Bearer(s.Token))
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	// nor does platform take the token
	resp = e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/wallet", nil, e2ekit.Bearer(s.Token))
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)

	w := dial(t)
	w.send(tHello, map[string]any{"token": s.Token, "client_version": "e2e"})
	var wel struct {
		welcome `msgpack:",inline"`
		Demo    bool `msgpack:"demo"`
	}
	w.expectMsg(tWelcome, &wel)
	require.True(t, wel.Demo, "welcome %+v", wel)
	require.Empty(t, wel.UserID, "welcome")
	require.EqualValues(t, 10000*credit, wel.Balance, "welcome: the demo balance")

	id := reqID()
	m := w.spin(id, credit)
	require.EqualValues(t, tSpinResult, m.Type, "spin: %+v", decode[wsError](t, m))
	res := decode[spinResult](t, m)
	require.True(t, strings.HasPrefix(res.RoundID, "demo-"), "round id %q", res.RoundID)
	require.Equal(t, wel.Balance-credit+res.TotalWin, res.Balance, "demo balance after the spin")
	// a retry gets the same spin
	again := decode[spinResult](t, w.spin(id, credit))
	require.Equal(t, res.Balance, again.Balance)
	require.Equal(t, res.Grid, again.Grid)

	// credits left: no refill
	w.send(tDemoRefill, nil)
	var e wsError
	w.expectMsg(tError, &e)
	require.Equal(t, "Conflict", e.Code, "refill with credits left")
}

// A player's session has no demo credits to refill.
func TestDemoRefillIsForDemoOnly(t *testing.T) {
	w, _ := login(t, e2ekit.NewPlayer(t, "game"))
	w.send(tDemoRefill, nil)
	var e wsError
	w.expectMsg(tError, &e)
	require.Equal(t, "Forbidden", e.Code)
}
