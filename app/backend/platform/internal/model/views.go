// Package model holds the API views of the platform service. IDs are strings
// and money is int64 cents (docs/07-protocol.md).
package model

import (
	"strconv"
	"time"

	"slotdemo/platform/internal/model/entity"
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

// SettleView answers a round settlement: the balance after it and the ledger
// entries it wrote (absent when the amount was zero).
type SettleView struct {
	Balance  int64  `json:"balance"`
	BetEntry string `json:"bet_entry_id,omitempty"`
	WinEntry string `json:"win_entry_id,omitempty"`
}

// NewSettleView answers with the balance right after the settlement, not the
// current one: a retry answers exactly what the first call did.
func NewSettleView(r *entity.SettledRound) *SettleView {
	v := &SettleView{Balance: r.BalanceAfter}
	if r.BetEntryID != 0 {
		v.BetEntry = id(r.BetEntryID)
	}
	if r.WinEntryID != 0 {
		v.WinEntry = id(r.WinEntryID)
	}
	return v
}
