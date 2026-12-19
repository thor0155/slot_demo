//go:build e2e

// End-to-end tests of the platform service against a running stack
// (task docker:up):
//
//	task platform:e2e
//
// AUTH_URL (http://localhost:8081), PLATFORM_URL (http://localhost:8087),
// PLATFORM_GRPC_ADDR (127.0.0.1:9087), MAILPIT_URL (http://127.0.0.1:8025)
// and SECRETS_DIR (<repo>/.secrets) can be overridden.
package e2e

import (
	"context"
	"fmt"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/grpcx"
	"google.golang.org/grpc/codes"
)

var ctx = context.Background()

// requireRefused asserts err is platform's refusal with the gRPC code and,
// when given, the error code.
func requireRefused(t *testing.T, err error, c codes.Code, code ...errorx.ErrorCode) {
	t.Helper()
	r, ok := grpcx.AsRefused(err)
	require.True(t, ok, "want a refusal, got %v", err)
	require.Equal(t, c, r.Status, "%v", err)
	if len(code) > 0 {
		require.Equal(t, code[0], r.ErrorCode, "%v", err)
	}
}

// The internal API's services, called as admin and payment do.
func wallets(t *testing.T) platformv1.WalletServiceClient { return e2ekit.PlatformWallets(t) }

func games(t *testing.T) platformv1.GameServiceClient { return e2ekit.PlatformGames(t) }

func providers(t *testing.T) platformv1.ProviderServiceClient { return e2ekit.PlatformProviders(t) }

func announcements(t *testing.T) platformv1.AnnouncementServiceClient {
	return platformv1.NewAnnouncementServiceClient(e2ekit.Platform(t))
}

func reports(t *testing.T) platformv1.ReportServiceClient {
	return platformv1.NewReportServiceClient(e2ekit.Platform(t))
}

const (
	credit      = 100 // cents
	signupBonus = 10000 * credit
	game        = "cosmic-cascade" // onboarded by platform-onboard
	launchURL   = "http://localhost:5173"
)

// stage is a test's own provider with one listed game of its own, so the
// provider API can be called as a provider would: on its game, for players
// who opened it.
type stage struct {
	prov e2ekit.Provider
	game string
}

func newStage(t *testing.T) *stage {
	t.Helper()
	p := e2ekit.NewProvider(t)
	return &stage{prov: p, game: p.AddGame(t, launchURL)}
}

// player signs up a player who opened the stage's game.
func (s *stage) player(t *testing.T) e2ekit.Player {
	t.Helper()
	p := e2ekit.NewPlayer(t, "platform")
	s.prov.Launch(t, p, s.game)
	return p
}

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
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var list []entry
	r.Into(t, &list)
	return list, r.Page.Total
}

func (s *stage) settleBody(p e2ekit.Player, round string, bet, win int64) map[string]any {
	return map[string]any{"user_id": p.ID, "game_code": s.game, "round_id": round, "bet": bet, "win": win}
}

func (s *stage) settle(t *testing.T, body map[string]any) e2ekit.Resp {
	t.Helper()
	return s.prov.Call(t, "POST", "/rounds/settle", body)
}

func roundID() string { return fmt.Sprintf("e2e-%d", time.Now().UnixNano()) }
