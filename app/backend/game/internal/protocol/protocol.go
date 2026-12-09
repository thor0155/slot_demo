// Package protocol defines the WebSocket messages of the game service
// (docs/07-protocol.md). Each frame carries a 1-byte message type and a
// msgpack payload. The Cocos client mirrors these in net/protocol/.
package protocol

import (
	"slotdemo/game/internal/slot"

	"github.com/thor0155/frameworks/realtime"
)

// Message types. Never renumber: clients depend on them.
const (
	TypeHello         realtime.MessageType = 1  // C→S Hello
	TypeWelcome       realtime.MessageType = 2  // S→C Welcome
	TypePing          realtime.MessageType = 3  // C→S (empty)
	TypePong          realtime.MessageType = 4  // S→C (empty)
	TypeSpinRequest   realtime.MessageType = 10 // C→S SpinRequest
	TypeSpinResult    realtime.MessageType = 11 // S→C SpinResult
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

// Balance update reasons.
const (
	ReasonDeposit     = "deposit"
	ReasonAdminAdjust = "admin_adjust"
)

type Hello struct {
	Token         string `msgpack:"token"`
	ClientVersion string `msgpack:"client_version"`
}

type GameState struct {
	GameCode           string `msgpack:"game_code"`
	FreeSpinsLeft      int    `msgpack:"free_spins_left"`
	FreeSpinBet        int64  `msgpack:"free_spin_bet"`
	FreeSpinTotalWin   int64  `msgpack:"free_spin_total_win"`
	FreeSpinMultiplier int    `msgpack:"free_spin_multiplier"`
}

type Welcome struct {
	UserID     string      `msgpack:"user_id"`
	Balance    int64       `msgpack:"balance"`
	GamesState []GameState `msgpack:"games_state"`
	ServerTime int64       `msgpack:"server_time"` // unix milliseconds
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
