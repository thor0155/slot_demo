package v202612100000

import "time"

// PaymentOrder is a top-up order. Status: pending → paid (the provider
// confirmed the payment) → credited (game credited the wallet); or failed /
// expired. A paid order is retried until game credits it.
type PaymentOrder struct {
	ID              uint64 `gorm:"primaryKey;autoIncrement"`
	UserID          uint64 `gorm:"not null;index:idx_payment_user_created,priority:1"`
	PackCode        string `gorm:"size:32;not null"`
	Amount          int64  `gorm:"not null"`               // price, in the (simulated) currency
	Credits         int64  `gorm:"not null"`               // credits granted, in cents
	Status          string `gorm:"size:16;not null;index"` // pending / paid / credited / failed / expired
	Provider        string `gorm:"size:16;not null"`
	ProviderTradeNo string `gorm:"size:64"`
	PaidAt          *time.Time
	CreditedAt      *time.Time
	CreditAttempts  int        `gorm:"not null;default:0"`
	NextCreditAt    *time.Time `gorm:"index"` // when the credit worker tries a paid order next
	CreditError     string     `gorm:"size:255"`
	CreatedAt       time.Time  `gorm:"not null;index:idx_payment_user_created,priority:2;index"`
	UpdatedAt       time.Time  `gorm:"not null"`
}

func (*PaymentOrder) TableName() string { return "payment_orders" }
