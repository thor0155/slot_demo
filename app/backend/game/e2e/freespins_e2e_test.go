//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"testing"

	"slotdemo/pkg/e2ekit"

	"github.com/stretchr/testify/require"
)

// TestFreeSpinsFeature spins until free spins trigger (about 1 in 380 paid
// spins), then plays the feature through and checks that free spins cost
// nothing and keep the triggering bet. Slow, so opt-in:
//
//	E2E_LONG=1 task game:e2e
func TestFreeSpinsFeature(t *testing.T) {
	if os.Getenv("E2E_LONG") == "" {
		t.Skip("set E2E_LONG=1")
	}
	p := e2ekit.NewPlayer(t, "game")
	w, _ := login(t, p)
	const bet = 2 * credit

	var res spinResult
	triggered := false
	for i := 0; i < 5000 && !triggered; i++ {
		m := w.spin(fmt.Sprintf("freespin-%s-%d", p.ID, i), bet)
		require.EqualValues(t, tSpinResult, m.Type, "spin %d: %+v", i, decode[wsError](t, m))
		res = decode[spinResult](t, m)
		triggered = res.FreeSpin != nil && res.FreeSpin.Left > 0
	}
	require.True(t, triggered, "no free spins in 5000 spins")
	t.Logf("triggered, %d free spins", res.FreeSpin.Left)

	// a reconnect sees the feature in Welcome
	_ = w.c.CloseNow()
	w, wel := login(t, p)
	require.EqualValues(t, res.FreeSpin.Left, wel.GamesState[0].FreeSpinsLeft, "welcome state")

	balance := res.Balance
	for n := 0; res.FreeSpin != nil && res.FreeSpin.Left > 0; n++ {
		// the requested bet is ignored during free spins
		m := w.spin(fmt.Sprintf("freespin-%s-free-%d", p.ID, n), 100*credit)
		require.EqualValues(t, tSpinResult, m.Type, "free spin %d: %+v", n, decode[wsError](t, m))
		res = decode[spinResult](t, m)
		require.True(t, res.IsFreeSpin, "free spin %d", n)
		require.EqualValues(t, bet, res.Bet, "free spin %d", n)
		require.EqualValues(t, balance+res.TotalWin, res.Balance, "free spin %d charged", n)
		balance = res.Balance
	}
	// back to paid spins
	res = decode[spinResult](t, w.spin(fmt.Sprintf("freespin-%s-after", p.ID), bet))
	require.False(t, res.IsFreeSpin, "after the feature: %+v", res)
	require.EqualValues(t, balance-bet+res.TotalWin, res.Balance, "after the feature")
}
