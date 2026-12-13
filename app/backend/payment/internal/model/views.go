// Package model holds the API views of the payment service.
package model

import (
	"strconv"
	"time"

	"slotdemo/payment/internal/model/entity"
)

// OrderView is an order as players see it. IDs are strings: JavaScript
// cannot hold every uint64.
type OrderView struct {
	ID         string     `json:"id"`
	PackCode   string     `json:"pack_code"`
	Amount     int64      `json:"amount"`
	Credits    int64      `json:"credits"`
	Status     string     `json:"status"`
	Provider   string     `json:"provider"`
	PayURL     string     `json:"pay_url,omitempty"` // only when created
	PaidAt     *time.Time `json:"paid_at,omitempty"`
	CreditedAt *time.Time `json:"credited_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

func NewOrderView(o *entity.PaymentOrder) *OrderView {
	return &OrderView{ID: strconv.FormatUint(o.ID, 10), PackCode: o.PackCode, Amount: o.Amount, Credits: o.Credits,
		Status: o.Status, Provider: o.Provider, PaidAt: o.PaidAt, CreditedAt: o.CreditedAt, CreatedAt: o.CreatedAt}
}

// AdminOrderView is an order as admin sees it: whose it is, the provider's
// trade number and how crediting went.
type AdminOrderView struct {
	*OrderView
	UserID          string     `json:"user_id"`
	ProviderTradeNo string     `json:"provider_trade_no"`
	CreditAttempts  int        `json:"credit_attempts"`
	NextCreditAt    *time.Time `json:"next_credit_at,omitempty"`
	CreditError     string     `json:"credit_error,omitempty"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func NewAdminOrderView(o *entity.PaymentOrder) *AdminOrderView {
	return &AdminOrderView{OrderView: NewOrderView(o), UserID: strconv.FormatUint(o.UserID, 10),
		ProviderTradeNo: o.ProviderTradeNo, CreditAttempts: o.CreditAttempts, NextCreditAt: o.NextCreditAt,
		CreditError: o.CreditError, UpdatedAt: o.UpdatedAt}
}

// PackView is a top-up pack with credits in cents.
type PackView struct {
	Code    string `json:"code"`
	Price   int64  `json:"price"`
	Credits int64  `json:"credits"`
}

// LimitsView is a player's deposit limits, amounts in the (simulated)
// currency.
type LimitsView struct {
	Limits []LimitView `json:"limits"`
	// IncreaseDelay is how long a looser limit waits, in seconds.
	IncreaseDelay int64 `json:"increase_delay"`
}

// LimitView is one deposit limit over a rolling window: daily (24 hours),
// weekly (7 days) or monthly (30 days).
type LimitView struct {
	Period        string            `json:"period"`
	PlatformLimit int64             `json:"platform_limit"`
	OwnLimit      *int64            `json:"own_limit"` // null: none of the player's own
	Limit         int64             `json:"limit"`     // the one that applies
	Used          int64             `json:"used"`      // pending, paid and credited orders of the window
	Remaining     int64             `json:"remaining"`
	Pending       *PendingLimitView `json:"pending"` // a looser limit waiting to apply
}

type PendingLimitView struct {
	OwnLimit    *int64    `json:"own_limit"`
	EffectiveAt time.Time `json:"effective_at"`
}
