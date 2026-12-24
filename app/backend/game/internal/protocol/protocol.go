// Package protocol defines the WebSocket messages of the game service
// (docs/07-protocol.md). Each frame carries a 1-byte message type and a
// msgpack payload. The Cocos client mirrors these in net/protocol/.
package protocol

import (
	"slotdemo/game/internal/slot"

	"github.com/thor0155/go-framework/realtime"
)

// Message types. Never renumber: clients depend on them.
const (
	TypeHello         realtime.MessageType = 1  // C→S Hello
	TypeWelcome       realtime.MessageType = 2  // S→C Welcome
	TypePing          realtime.MessageType = 3  // C→S (empty)
	TypePong          realtime.MessageType = 4  // S→C (empty)
	TypeSpinRequest   realtime.MessageType = 10 // C→S SpinRequest
	TypeSpinResult    realtime.MessageType = 11 // S→C SpinResult
	TypeDemoRefill    realtime.MessageType = 12 // C→S (empty): demo play only; answered by BalanceUpdate{demo_refill}
	TypeBalanceUpdate realtime.MessageType = 20 // S→C BalanceUpdate
	TypeKicked        realtime.MessageType = 30 // S→C Kicked
	TypeError         realtime.MessageType = 99 // S→C Error
)

// Kick reasons.
const (
	KickDuplicateLogin = "duplicate_login"
	KickBanned         = "banned"
	KickMaintenance    = "maintenance"
	KickAdmin          = "admin"
)

// Balance update reasons: the platform ledger entry types that change a
// balance outside a spin.
const (
	ReasonDeposit     = "deposit"
	ReasonAdminAdjust = "admin_adjust"
	ReasonBonus       = "bonus"        // credits the operator gave
	ReasonRefund      = "bet_rollback" // a cancelled spin's bet was refunded
	ReasonPayout      = "payout"       // a win paid late, by the recovery worker
	// ReasonDemoRefill: demo credits refilled (demo play: no ledger entry behind it).
	ReasonDemoRefill = "demo_refill"
)

type Hello struct {
	Token         string `msgpack:"token"`
	ClientVersion string `msgpack:"client_version"`
}

// GameState is sent in Welcome (msgpack) and in GET /lobby (JSON).
type GameState struct {
	GameCode           string `json:"game_code" msgpack:"game_code"`
	FreeSpinsLeft      int    `json:"free_spins_left" msgpack:"free_spins_left"`
	FreeSpinBet        int64  `json:"free_spin_bet" msgpack:"free_spin_bet"`
	FreeSpinTotalWin   int64  `json:"free_spin_total_win" msgpack:"free_spin_total_win"`
	FreeSpinMultiplier int    `json:"free_spin_multiplier" msgpack:"free_spin_multiplier"`
}

type Welcome struct {
	UserID     string      `msgpack:"user_id"` // empty in demo play
	Balance    int64       `msgpack:"balance"`
	GamesState []GameState `msgpack:"games_state"`
	ServerTime int64       `msgpack:"server_time"` // unix milliseconds
	// Demo: the session plays with virtual demo credits (docs/02-game-service.md#demo-play).
	Demo bool `msgpack:"demo,omitempty"`
}

type SpinRequest struct {
	ReqID    string `msgpack:"req_id"` // client-generated, 8..40 chars [A-Za-z0-9_-]; retry with the same id
	GameCode string `msgpack:"game_code"`
	Bet      int64  `msgpack:"bet"` // cents; ignored during free spins
}

type SpinResult struct {
	ReqID   string `msgpack:"req_id"`
	RoundID string `msgpack:"round_id"`
	*slot.Result
	Balance int64 `msgpack:"balance"`
	// BalancePending is set when the win of a free spin is not paid yet
	// (platform did not answer): Balance is then unknown and 0. The win is
	// paid in the background and pushed as BalanceUpdate{payout}.
	BalancePending bool `msgpack:"balance_pending,omitempty"`
}

type BalanceUpdate struct {
	Balance int64  `msgpack:"balance"`
	Reason  string `msgpack:"reason"`
	RefID   string `msgpack:"ref_id"`
}

type Kicked struct {
	Reason string `msgpack:"reason"`
}

type Error struct {
	Code    string `msgpack:"code"`
	Message string `msgpack:"message"`
	ReqID   string `msgpack:"req_id,omitempty"`
}
