// Package entity maps the game_db tables. Money columns are int64 cents.
// Wallets live in platform (docs/10-platform.md).
package entity

import "time"

// Round statuses. A spin records its round as pending, takes the bet on
// platform (debited), then pays the win there (settled). A pending round
// whose bet may or may not have been taken is rolled back.
const (
	RoundPending    = "pending"
	RoundDebited    = "debited"
	RoundSettled    = "settled"
	RoundRolledBack = "rolled_back"
)

type Round struct {
	ID           uint64 `gorm:"primaryKey"`
	UserID       uint64
	GameCode     string
	ReqID        string // "{user_id}:{client req_id}", unique
	RoundRef     string // platform round ID, random and unique; tx IDs are derived from it
	Status       string
	Bet          int64
	Win          int64
	IsFreeSpin   bool
	Result       string // JSON of slot.Result
	BalanceAfter int64  // known once settled, or once debited for a paid spin
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Platform transaction IDs of a round.
func (r *Round) DebitTxID() string    { return r.RoundRef + "-bet" }
func (r *Round) CreditTxID() string   { return r.RoundRef + "-win" }
func (r *Round) RollbackTxID() string { return r.RoundRef + "-rb" }

func (*Round) TableName() string { return "rounds" }

type PlayerGameState struct {
	UserID             uint64 `gorm:"primaryKey;autoIncrement:false"`
	GameCode           string `gorm:"primaryKey"`
	FreeSpinsLeft      int32
	FreeSpinBet        int64
	FreeSpinTotalWin   int64
	FreeSpinMultiplier int32
	UpdatedAt          time.Time
}

func (*PlayerGameState) TableName() string { return "player_game_state" }

type Outbox struct {
	ID          uint64 `gorm:"primaryKey"`
	Topic       string
	Payload     string
	CreatedAt   time.Time
	PublishedAt *time.Time
}

func (*Outbox) TableName() string { return "outbox" }

type Setting struct {
	Key       string `gorm:"primaryKey"`
	Value     string
	UpdatedAt time.Time
}

func (*Setting) TableName() string { return "settings" }
