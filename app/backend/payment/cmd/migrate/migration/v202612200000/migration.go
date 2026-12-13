// Package v202612200000 adds deposit limits and the mock provider's own
// trade records, which payment queries to confirm a callback (frozen
// snapshot).
package v202612200000

import (
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// DepositLimit holds a player's own deposit limits, in the (simulated)
// currency; 0 is none (the platform's limit applies). Pending* is a looser
// raise (0: remove), applied at its Pending*At; each period waits on its own.
type DepositLimit struct {
	UserID           uint64 `gorm:"primaryKey;autoIncrement:false"`
	Daily            int64  `gorm:"not null;default:0"`
	Weekly           int64  `gorm:"not null;default:0"`
	Monthly          int64  `gorm:"not null;default:0"`
	PendingDaily     *int64
	PendingWeekly    *int64
	PendingMonthly   *int64
	PendingDailyAt   *time.Time
	PendingWeeklyAt  *time.Time
	PendingMonthlyAt *time.Time
	UpdatedAt        time.Time `gorm:"not null"`
}

func (*DepositLimit) TableName() string { return "deposit_limits" }

// MockTrade is what the mock provider recorded for an order: the provider's
// side of the payment, kept in payment_db only because the provider is
// simulated in this service.
type MockTrade struct {
	OrderID   uint64    `gorm:"primaryKey;autoIncrement:false"`
	TradeNo   string    `gorm:"size:64;not null"`
	Amount    int64     `gorm:"not null"`
	Status    string    `gorm:"size:16;not null"` // paid / failed
	CreatedAt time.Time `gorm:"not null"`
}

func (*MockTrade) TableName() string { return "mock_trades" }

var GormMigration = &gormigrate.Migration{
	ID: "202612200000",
	Migrate: func(tx *gorm.DB) error {
		return tx.AutoMigrate(&DepositLimit{}, &MockTrade{})
	},
	Rollback: func(tx *gorm.DB) error {
		return tx.Migrator().DropTable(&DepositLimit{}, &MockTrade{})
	},
}
