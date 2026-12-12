//go:build e2e

// End-to-end tests of the platform service against a running stack
// (task docker:up):
//
//	task platform:e2e
//
// AUTH_URL (http://localhost:8081), PLATFORM_URL (http://localhost:8087),
// MAILPIT_URL (http://127.0.0.1:8025) and SECRETS_DIR (<repo>/.secrets) can
// be overridden.
package e2e

import (
	"fmt"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
)

const (
	credit      = 100 // cents
	signupBonus = 10000 * credit
	game        = "cosmic-cascade"
)

// ------------------------------------------------------------------ wallet

type wallet struct {
	UserID  string `json:"user_id"`
	Balance int64  `json:"balance"`
}

type entry struct {
	ID           string `json:"id"`
	UserID       string `json:"user_id"`
	Type         string `json:"type"`
	Amount       int64  `json:"amount"`
	BalanceAfter int64  `json:"balance_after"`
	RefType      string `json:"ref_type"`
	RefID        string `json:"ref_id"`
}

type settled struct {
	Balance  int64  `json:"balance"`
	BetEntry string `json:"bet_entry_id"`
	WinEntry string `json:"win_entry_id"`
}

func ledger(t *testing.T, p e2ekit.Player, query string) ([]entry, int64) {
	t.Helper()
	r := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/wallet/ledger?"+query, nil, e2ekit.Bearer(p.Access))
	e2ekit.Expect(t, r, 200, "")
	var list []entry
	r.Into(t, &list)
	return list, r.Page.Total
}

func settleBody(p e2ekit.Player, round string, bet, win int64) map[string]any {
	return map[string]any{"user_id": p.ID, "game_code": game, "round_id": round, "bet": bet, "win": win}
}

func settle(t *testing.T, body map[string]any) e2ekit.Resp {
	t.Helper()
	return e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/internal/v1/rounds/settle", body, e2ekit.Internal(t))
}

func roundID() string { return fmt.Sprintf("e2e-%d", time.Now().UnixNano()) }
