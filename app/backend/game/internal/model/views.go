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
