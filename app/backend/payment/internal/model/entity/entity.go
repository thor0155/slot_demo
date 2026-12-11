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
