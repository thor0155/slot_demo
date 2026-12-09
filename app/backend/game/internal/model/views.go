// Package model holds the API views of the game service. IDs are strings and
// money is int64 cents (docs/07-protocol.md).
package model

import (
	"encoding/json"
	"strconv"
	"time"

	"slotdemo/game/internal/model/entity"
)

func id(v uint64) string { return strconv.FormatUint(v, 10) }

type WalletView struct {
	UserID    string    `json:"user_id"`
	Balance   int64     `json:"balance"`
	UpdatedAt time.Time `json:"updated_at"`
}

func NewWalletView(w *entity.Wallet) *WalletView {
	return &WalletView{UserID: id(w.UserID), Balance: w.Balance, UpdatedAt: w.UpdatedAt}
}

type LedgerView struct {
	ID           string    `json:"id"`
	UserID       string    `json:"user_id"`
	Type         string    `json:"type"`
	Amount       int64     `json:"amount"`
	BalanceAfter int64     `json:"balance_after"`
	RefType      string    `json:"ref_type"`
	RefID        string    `json:"ref_id"`
	Operator     string    `json:"operator,omitempty"`
	Remark       string    `json:"remark,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

func NewLedgerView(e *entity.LedgerEntry) *LedgerView {
	return &LedgerView{ID: id(e.ID), UserID: id(e.UserID), Type: e.Type, Amount: e.Amount, BalanceAfter: e.BalanceAfter,
		RefType: e.RefType, RefID: e.RefID, Operator: e.Operator, Remark: e.Remark, CreatedAt: e.CreatedAt}
}

type RoundView struct {
	ID           string          `json:"id"`
	UserID       string          `json:"user_id"`
	GameCode     string          `json:"game_code"`
	Bet          int64           `json:"bet"`
	Win          int64           `json:"win"`
	IsFreeSpin   bool            `json:"is_free_spin"`
	BalanceAfter int64           `json:"balance_after"`
	CreatedAt    time.Time       `json:"created_at"`
	Result       json.RawMessage `json:"result,omitempty"` // details only
}

func NewRoundView(r *entity.Round, withResult bool) *RoundView {
	v := &RoundView{ID: id(r.ID), UserID: id(r.UserID), GameCode: r.GameCode, Bet: r.Bet, Win: r.Win,
		IsFreeSpin: r.IsFreeSpin, BalanceAfter: r.BalanceAfter, CreatedAt: r.CreatedAt}
	if withResult {
		v.Result = json.RawMessage(r.Result)
	}
	return v
}

type OrderView struct {
	ID        string     `json:"id"`
	PackCode  string     `json:"pack_code"`
	Amount    int64      `json:"amount"`
	Credits   int64      `json:"credits"`
	Status    string     `json:"status"`
	Provider  string     `json:"provider"`
	PayURL    string     `json:"pay_url,omitempty"` // only when created
	PaidAt    *time.Time `json:"paid_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

func NewOrderView(o *entity.PaymentOrder) *OrderView {
	return &OrderView{ID: id(o.ID), PackCode: o.PackCode, Amount: o.Amount, Credits: o.Credits, Status: o.Status,
		Provider: o.Provider, PaidAt: o.PaidAt, CreatedAt: o.CreatedAt}
}
