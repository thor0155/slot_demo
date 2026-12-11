// Package v202612110000 is the initial platform schema (frozen snapshot).
// All money columns are int64 in cents (1 credit = 100).
package v202612110000

import "time"

type Wallet struct {
	UserID    uint64    `gorm:"primaryKey;autoIncrement:false"`
	Balance   int64     `gorm:"not null"`
	Version   uint64    `gorm:"not null;default:0"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (*Wallet) TableName() string { return "wallets" }

type WalletLedger struct {
	ID             uint64    `gorm:"primaryKey;autoIncrement"`
	UserID         uint64    `gorm:"not null;index:idx_ledger_user_created,priority:1"`
	Type           string    `gorm:"size:16;not null;index"` // signup_bonus / bet / payout / deposit / admin_adjust
	Amount         int64     `gorm:"not null"`
	BalanceAfter   int64     `gorm:"not null"`
	RefType        string    `gorm:"size:16;not null"` // round / payment / admin / wallet
	RefID          string    `gorm:"size:100;not null"`
	IdempotencyKey string    `gorm:"size:128;not null;uniqueIndex"`
	Operator       string    `gorm:"size:64"`
	Remark         string    `gorm:"size:255"`
	CreatedAt      time.Time `gorm:"not null;index:idx_ledger_user_created,priority:2;index"`
}

func (*WalletLedger) TableName() string { return "wallet_ledger" }

// SettledRound records every settled round, including one that moved no
// money (bet 0, win 0), so a retry of any round is checked against it.
type SettledRound struct {
	ID           uint64    `gorm:"primaryKey;autoIncrement"`
	GameCode     string    `gorm:"size:32;not null;uniqueIndex:uk_round,priority:1"`
	RoundID      string    `gorm:"size:64;not null;uniqueIndex:uk_round,priority:2"`
	UserID       uint64    `gorm:"not null;index"`
	Bet          int64     `gorm:"not null"`
	Win          int64     `gorm:"not null"`
	BalanceAfter int64     `gorm:"not null"`
	BetEntryID   uint64    `gorm:"not null;default:0"` // 0: no bet entry
	WinEntryID   uint64    `gorm:"not null;default:0"` // 0: no payout entry
	CreatedAt    time.Time `gorm:"not null"`
}

func (*SettledRound) TableName() string { return "settled_rounds" }

type Outbox struct {
	ID          uint64     `gorm:"primaryKey;autoIncrement"`
	Topic       string     `gorm:"size:64;not null"`
	Payload     string     `gorm:"type:json;not null"`
	CreatedAt   time.Time  `gorm:"not null"`
	PublishedAt *time.Time `gorm:"index"`
}

func (*Outbox) TableName() string { return "outbox" }
