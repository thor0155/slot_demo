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

// Report day statuses: open while its figures may still change.
const (
	ReportOpen   = "open"
	ReportClosed = "closed"
)

// ReportDay is one report day of the cash report; its date reads back as
// midnight UTC, the day itself runs in the report timezone.
type ReportDay struct {
	Day             time.Time `gorm:"primaryKey"`
	Status          string
	Created         int64
	Paid            int64
	PaidAmount      int64
	Credited        int64
	CreditedCredits int64
	RebuiltAt       time.Time
}

func (*ReportDay) TableName() string { return "report_days" }

// ReportPaymentDaily is one provider's orders of one pack on one day.
type ReportPaymentDaily struct {
	Day             time.Time `gorm:"primaryKey"`
	Provider        string    `gorm:"primaryKey"`
	PackCode        string    `gorm:"primaryKey"`
	Created         int64
	Paid            int64
	PaidAmount      int64
	Credited        int64
	CreditedCredits int64
	Failed          int64
	Expired         int64
}

func (*ReportPaymentDaily) TableName() string { return "report_payment_daily" }

// Reconciliation kinds, run statuses and item statuses.
const (
	ReconProvider = "provider"
	ReconPlatform = "platform"

	RunRunning = "running"
	RunDone    = "done"
	RunFailed  = "failed"

	ItemOpen     = "open"
	ItemResolved = "resolved"
	ItemCleared  = "cleared"
)

// ReconRun is one reconciliation of a day and kind.
type ReconRun struct {
	ID         uint64 `gorm:"primaryKey"`
	Day        time.Time
	Kind       string
	Status     string
	Matched    int64
	Issues     int64
	Cleared    int64
	StartedBy  string
	RunningKey *string
	Error      string
	StartedAt  time.Time
	FinishedAt *time.Time
}

func (*ReconRun) TableName() string { return "recon_runs" }

// ReconItem is one issue of a day and kind, kept across runs.
type ReconItem struct {
	ID         uint64 `gorm:"primaryKey"`
	Day        time.Time
	Kind       string
	Issue      string
	ItemKey    string
	OrderID    uint64
	TradeNo    string
	Ours       string // JSON
	Theirs     string // JSON
	Status     string
	FirstRunID uint64
	LastRunID  uint64
	ResolvedBy string
	ResolvedAt *time.Time
	Note       string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (*ReconItem) TableName() string { return "recon_items" }
