// Package v202612080000 is the initial game schema (frozen snapshot).
// All money columns are int64 in cents (1 credit = 100).
package v202612080000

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
	RefType        string    `gorm:"size:16;not null"` // round / payment / admin
	RefID          string    `gorm:"size:64;not null"`
	IdempotencyKey string    `gorm:"size:96;not null;uniqueIndex"`
	Operator       string    `gorm:"size:64"`
	Remark         string    `gorm:"size:255"`
	CreatedAt      time.Time `gorm:"not null;index:idx_ledger_user_created,priority:2;index"`
}

func (*WalletLedger) TableName() string { return "wallet_ledger" }

type Round struct {
	ID           uint64    `gorm:"primaryKey;autoIncrement"`
	UserID       uint64    `gorm:"not null;index:idx_rounds_user_created,priority:1"`
	GameCode     string    `gorm:"size:32;not null"`
	ReqID        string    `gorm:"size:64;not null;uniqueIndex"`
	Bet          int64     `gorm:"not null"`
	Win          int64     `gorm:"not null"`
	IsFreeSpin   bool      `gorm:"not null"`
	Result       string    `gorm:"type:json;not null"`
	BalanceAfter int64     `gorm:"not null"`
	CreatedAt    time.Time `gorm:"not null;index:idx_rounds_user_created,priority:2;index"`
}

func (*Round) TableName() string { return "rounds" }

type PlayerGameState struct {
	UserID             uint64    `gorm:"primaryKey;autoIncrement:false"`
	GameCode           string    `gorm:"primaryKey;size:32"`
	FreeSpinsLeft      int32     `gorm:"not null;default:0"`
	FreeSpinBet        int64     `gorm:"not null;default:0"`
	FreeSpinTotalWin   int64     `gorm:"not null;default:0"`
	FreeSpinMultiplier int32     `gorm:"not null;default:0"`
	UpdatedAt          time.Time `gorm:"not null"`
}

func (*PlayerGameState) TableName() string { return "player_game_state" }

type PaymentOrder struct {
	ID              uint64 `gorm:"primaryKey;autoIncrement"`
	UserID          uint64 `gorm:"not null;index:idx_payment_user_created,priority:1"`
	PackCode        string `gorm:"size:32;not null"`
	Amount          int64  `gorm:"not null"`               // price, in cents of the (simulated) currency
	Credits         int64  `gorm:"not null"`               // credits granted, in cents
	Status          string `gorm:"size:16;not null;index"` // pending / paid / failed / expired
	Provider        string `gorm:"size:16;not null"`
	ProviderTradeNo string `gorm:"size:64"`
	PaidAt          *time.Time
	CreatedAt       time.Time `gorm:"not null;index:idx_payment_user_created,priority:2;index"`
	UpdatedAt       time.Time `gorm:"not null"`
}

func (*PaymentOrder) TableName() string { return "payment_orders" }

type Outbox struct {
	ID          uint64     `gorm:"primaryKey;autoIncrement"`
	Topic       string     `gorm:"size:64;not null"`
	Payload     string     `gorm:"type:json;not null"`
	CreatedAt   time.Time  `gorm:"not null"`
	PublishedAt *time.Time `gorm:"index"`
}

func (*Outbox) TableName() string { return "outbox" }

type Setting struct {
	Key       string    `gorm:"primaryKey;size:64"`
	Value     string    `gorm:"type:json;not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (*Setting) TableName() string { return "settings" }
