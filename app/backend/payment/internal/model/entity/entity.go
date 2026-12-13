// Package entity holds the table rows of the payment service.
package entity

import "time"

const (
	OrderPending  = "pending"  // waiting for the player to pay
	OrderPaid     = "paid"     // the provider confirmed; waiting for platform to credit
	OrderCredited = "credited" // platform credited the wallet
	OrderFailed   = "failed"
	OrderExpired  = "expired"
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
	CreditedAt      *time.Time
	CreditAttempts  int
	NextCreditAt    *time.Time
	CreditError     string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (*PaymentOrder) TableName() string { return "payment_orders" }

// DepositLimit holds a player's own deposit limits in the (simulated)
// currency; 0 is none, so the platform's limit applies. A looser change waits
// in Pending* until its Pending*At (docs/03-payment.md#deposit-limits).
type DepositLimit struct {
	UserID           uint64 `gorm:"primaryKey"`
	Daily            int64
	Weekly           int64
	Monthly          int64
	PendingDaily     *int64
	PendingWeekly    *int64
	PendingMonthly   *int64
	PendingDailyAt   *time.Time
	PendingWeeklyAt  *time.Time
	PendingMonthlyAt *time.Time
	UpdatedAt        time.Time
}

func (*DepositLimit) TableName() string { return "deposit_limits" }

// Mock trade statuses.
const (
	TradePaid   = "paid"
	TradeFailed = "failed"
)

// MockTrade is the mock provider's own record of an order's payment. A real
// provider keeps these on its side; payment only queries them.
type MockTrade struct {
	OrderID   uint64 `gorm:"primaryKey"`
	TradeNo   string
	Amount    int64
	Status    string
	CreatedAt time.Time
}

func (*MockTrade) TableName() string { return "mock_trades" }
