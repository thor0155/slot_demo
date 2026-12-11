// Package v202612120000 adds debit, credit and rollback (phase 4.5.2):
// settled_rounds becomes rounds, plus round_transactions (frozen snapshot).
package v202612120000

import "time"

// Round is one game round, from a settle call or from debit, credit and
// rollback calls.
type Round struct {
	ID           uint64    `gorm:"primaryKey;autoIncrement"`
	GameCode     string    `gorm:"size:32;not null;uniqueIndex:uk_round,priority:1"`
	RoundID      string    `gorm:"size:64;not null;uniqueIndex:uk_round,priority:2"`
	UserID       uint64    `gorm:"not null;index"`
	Status       string    `gorm:"size:8;not null"` // open / closed
	Mode         string    `gorm:"size:8;not null"` // settle / tx
	Bet          int64     `gorm:"not null"`        // net of rolled back debits
	Win          int64     `gorm:"not null"`
	BalanceAfter int64     `gorm:"not null"`
	CreatedAt    time.Time `gorm:"not null"`
	UpdatedAt    time.Time `gorm:"not null"`
}

func (*Round) TableName() string { return "rounds" }

// RoundTransaction is one call on a round, with the answer it got.
type RoundTransaction struct {
	ID           uint64    `gorm:"primaryKey;autoIncrement"`
	GameCode     string    `gorm:"size:32;not null;uniqueIndex:uk_round_tx,priority:1;uniqueIndex:uk_round_tx_ref,priority:1"`
	TxID         string    `gorm:"size:96;not null;uniqueIndex:uk_round_tx,priority:2"`
	RoundID      string    `gorm:"size:64;not null"`
	UserID       uint64    `gorm:"not null;index"`
	Type         string    `gorm:"size:8;not null"` // debit / credit / rollback
	Amount       int64     `gorm:"not null"`
	RefTxID      *string   `gorm:"size:96;uniqueIndex:uk_round_tx_ref,priority:2"` // rollback: the debit; NULL otherwise
	Final        bool      `gorm:"not null;default:false"`
	LedgerID     uint64    `gorm:"not null;default:0"`
	BalanceAfter int64     `gorm:"not null"`
	CreatedAt    time.Time `gorm:"not null"`
}

func (*RoundTransaction) TableName() string { return "round_transactions" }

// SettledRound is the table this migration replaces, for its rollback.
type SettledRound struct {
	ID           uint64    `gorm:"primaryKey;autoIncrement"`
	GameCode     string    `gorm:"size:32;not null;uniqueIndex:uk_round,priority:1"`
	RoundID      string    `gorm:"size:64;not null;uniqueIndex:uk_round,priority:2"`
	UserID       uint64    `gorm:"not null;index"`
	Bet          int64     `gorm:"not null"`
	Win          int64     `gorm:"not null"`
	BalanceAfter int64     `gorm:"not null"`
	BetEntryID   uint64    `gorm:"not null;default:0"`
	WinEntryID   uint64    `gorm:"not null;default:0"`
	CreatedAt    time.Time `gorm:"not null"`
}

func (*SettledRound) TableName() string { return "settled_rounds" }
