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

// PackView is a top-up pack with credits in cents.
type PackView struct {
	Code    string `json:"code"`
	Price   int64  `json:"price"`
	Credits int64  `json:"credits"`
}
