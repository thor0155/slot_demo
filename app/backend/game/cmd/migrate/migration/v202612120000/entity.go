// Package v202612120000 moves the wallets to platform (phase 4.5.2): rounds
// get a status and a platform round ID, and the wallet tables are archived
// as *_legacy_202612 (their balances are not carried over; platform's
// wallets are used from now on).
package v202612120000

import "time"

// Round has only the columns this migration adds (frozen snapshot).
type Round struct {
	RoundRef  string    `gorm:"size:40;not null;default:''"`
	Status    string    `gorm:"size:12;not null;default:'settled';index:idx_rounds_status_updated,priority:1"`
	UpdatedAt time.Time `gorm:"not null;default:CURRENT_TIMESTAMP(3);index:idx_rounds_status_updated,priority:2"`
}

func (*Round) TableName() string { return "rounds" }

// Wallet and WalletLedger are the archived tables, recreated empty by the
// rollback when an earlier build of this migration had dropped them.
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
	Type           string    `gorm:"size:16;not null;index"`
	Amount         int64     `gorm:"not null"`
	BalanceAfter   int64     `gorm:"not null"`
	RefType        string    `gorm:"size:16;not null"`
	RefID          string    `gorm:"size:64;not null"`
	IdempotencyKey string    `gorm:"size:96;not null;uniqueIndex"`
	Operator       string    `gorm:"size:64"`
	Remark         string    `gorm:"size:255"`
	CreatedAt      time.Time `gorm:"not null;index:idx_ledger_user_created,priority:2;index"`
}

func (*WalletLedger) TableName() string { return "wallet_ledger" }
