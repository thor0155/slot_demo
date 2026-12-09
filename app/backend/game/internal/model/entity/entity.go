// Package entity maps the game_db tables. Money columns are int64 cents.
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
	RefID          string
	IdempotencyKey string
	Operator       string
	Remark         string
	CreatedAt      time.Time
}

func (*LedgerEntry) TableName() string { return "wallet_ledger" }

type Round struct {
	ID           uint64 `gorm:"primaryKey"`
	UserID       uint64
	GameCode     string
	ReqID        string // "{user_id}:{client req_id}", unique
	Bet          int64
	Win          int64
	IsFreeSpin   bool
	Result       string // JSON of slot.Result
	BalanceAfter int64
	CreatedAt    time.Time
}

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

// Payment order statuses.
const (
	OrderPending = "pending"
	OrderPaid    = "paid"
	OrderFailed  = "failed"
	OrderExpired = "expired"
)

type PaymentOrder struct {
	ID              uint64 `gorm:"primaryKey"`
	UserID          uint64
	PackCode        string
	Amount          int64 // price in (simulated) TWD
	Credits         int64 // cents
	Status          string
	Provider        string
	ProviderTradeNo string
	PaidAt          *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (*PaymentOrder) TableName() string { return "payment_orders" }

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
