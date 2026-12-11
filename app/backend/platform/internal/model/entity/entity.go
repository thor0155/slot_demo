// Package entity maps the platform_db tables. Money columns are int64 cents.
package entity

import "time"

type Wallet struct {
	UserID    uint64 `gorm:"primaryKey;autoIncrement:false"`
	Balance   int64
	Version   uint64
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (*Wallet) TableName() string { return "wallets" }

// Ledger entry types.
const (
	LedgerSignupBonus = "signup_bonus"
	LedgerBet         = "bet"
	LedgerPayout      = "payout"
	LedgerDeposit     = "deposit"
	LedgerAdminAdjust = "admin_adjust"
)

// Ledger reference types.
const (
	RefRound   = "round"
	RefPayment = "payment"
	RefAdmin   = "admin"
	RefWallet  = "wallet"
)

type LedgerEntry struct {
	ID             uint64 `gorm:"primaryKey"`
	UserID         uint64
	Type           string
	Amount         int64
	BalanceAfter   int64
	RefType        string
	RefID          string // round: "{game_code}:{round_id}"; payment: order ID; admin: idempotency key
	IdempotencyKey string
	Operator       string
	Remark         string
	CreatedAt      time.Time
}

func (*LedgerEntry) TableName() string { return "wallet_ledger" }

type SettledRound struct {
	ID           uint64 `gorm:"primaryKey"`
	GameCode     string
	RoundID      string
	UserID       uint64
	Bet          int64
	Win          int64
	BalanceAfter int64
	BetEntryID   uint64 // 0: none
	WinEntryID   uint64 // 0: none
	CreatedAt    time.Time
}

func (*SettledRound) TableName() string { return "settled_rounds" }

type Outbox struct {
	ID          uint64 `gorm:"primaryKey"`
	Topic       string
	Payload     string
	CreatedAt   time.Time
	PublishedAt *time.Time
}

func (*Outbox) TableName() string { return "outbox" }
