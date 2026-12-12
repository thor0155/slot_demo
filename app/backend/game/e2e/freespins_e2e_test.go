//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"testing"

	"slotdemo/pkg/e2ekit"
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
		if m.Type != tSpinResult {
			t.Fatalf("spin %d: %+v", i, decode[wsError](t, m))
		}
		res = decode[spinResult](t, m)
		triggered = res.FreeSpin != nil && res.FreeSpin.Left > 0
	}
	if !triggered {
		t.Fatal("no free spins in 5000 spins")
	}
	t.Logf("triggered, %d free spins", res.FreeSpin.Left)

	// a reconnect sees the feature in Welcome
	w.c.CloseNow()
	w, wel := login(t, p)
	if wel.GamesState[0].FreeSpinsLeft != res.FreeSpin.Left {
		t.Fatalf("welcome state %+v, want %d left", wel.GamesState, res.FreeSpin.Left)
	}

	balance := res.Balance
	for n := 0; res.FreeSpin != nil && res.FreeSpin.Left > 0; n++ {
		// the requested bet is ignored during free spins
		m := w.spin(fmt.Sprintf("freespin-%s-free-%d", p.ID, n), 100*credit)
		if m.Type != tSpinResult {
			t.Fatalf("free spin %d: %+v", n, decode[wsError](t, m))
		}
		res = decode[spinResult](t, m)
		if !res.IsFreeSpin || res.Bet != bet {
			t.Fatalf("free spin %d: is_free=%v bet=%d", n, res.IsFreeSpin, res.Bet)
		}
		if res.Balance != balance+res.TotalWin {
			t.Fatalf("free spin %d charged: balance %d, want %d", n, res.Balance, balance+res.TotalWin)
		}
		balance = res.Balance
	}
	// back to paid spins
	res = decode[spinResult](t, w.spin(fmt.Sprintf("freespin-%s-after", p.ID), bet))
	if res.IsFreeSpin || res.Balance != balance-bet+res.TotalWin {
		t.Fatalf("after the feature: %+v", res)
	}
}
