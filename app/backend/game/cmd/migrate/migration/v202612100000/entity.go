// Package v202612100000 drops payment_orders: top-up orders moved to the
// payment service (payment_db). Old game orders are not migrated; their
// deposits stay in wallet_ledger.
package v202612100000

import "time"

// PaymentOrder is the dropped table as v202612080000 created it (frozen
// snapshot), so a rollback recreates it empty.
type PaymentOrder struct {
	ID              uint64 `gorm:"primaryKey;autoIncrement"`
	UserID          uint64 `gorm:"not null;index:idx_payment_user_created,priority:1"`
	PackCode        string `gorm:"size:32;not null"`
	Amount          int64  `gorm:"not null"`
	Credits         int64  `gorm:"not null"`
	Status          string `gorm:"size:16;not null;index"`
	Provider        string `gorm:"size:16;not null"`
	ProviderTradeNo string `gorm:"size:64"`
	PaidAt          *time.Time
	CreatedAt       time.Time `gorm:"not null;index:idx_payment_user_created,priority:2;index"`
	UpdatedAt       time.Time `gorm:"not null"`
}

func (*PaymentOrder) TableName() string { return "payment_orders" }
