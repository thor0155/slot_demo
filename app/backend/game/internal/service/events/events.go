// Package events defines the NATS events of the game service and writes them
// to the transactional outbox (see service/outbox for publishing).
package events

import (
	"encoding/json"
	"strconv"
	"time"

	"slotdemo/game/internal/dao/outboxd"
	"slotdemo/game/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewWriter)

// Subjects.
const (
	RoundSettled  = "game.round.settled"
	WalletChanged = "game.wallet.changed"
)

// RoundSettledEvent is published once per settled round. Consumers
// deduplicate by RoundID (delivery is at least once).
type RoundSettledEvent struct {
	RoundID    string    `json:"round_id"`
	UserID     string    `json:"user_id"`
	GameCode   string    `json:"game_code"`
	Bet        int64     `json:"bet"`
	Win        int64     `json:"win"`
	Multiplier int       `json:"multiplier"`
	IsFreeSpin bool      `json:"is_free_spin"`
	CreatedAt  time.Time `json:"created_at"`
}

// WalletChangedEvent is published once per ledger entry. Consumers
// deduplicate by LedgerID.
type WalletChangedEvent struct {
	LedgerID     string    `json:"ledger_id"`
	UserID       string    `json:"user_id"`
	Type         string    `json:"type"`
	Amount       int64     `json:"amount"`
	BalanceAfter int64     `json:"balance_after"`
	RefID        string    `json:"ref_id"`
	CreatedAt    time.Time `json:"created_at"`
}

// Writer adds events to the outbox inside the caller's transaction, so the
// event exists if and only if the business change committed.
type Writer struct{ dao outboxd.OutboxDao }

func NewWriter(dao outboxd.OutboxDao) *Writer { return &Writer{dao: dao} }

func (w *Writer) Add(tx *gorm.DB, topic string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return errors.WithStack(err)
	}
	return w.dao.Add(tx, &entity.Outbox{Topic: topic, Payload: string(b), CreatedAt: time.Now()})
}

// LedgerEntry adds the wallet.changed event of e.
func (w *Writer) LedgerEntry(tx *gorm.DB, e *entity.LedgerEntry) error {
	return w.Add(tx, WalletChanged, WalletChangedEvent{
		LedgerID: strconv.FormatUint(e.ID, 10), UserID: strconv.FormatUint(e.UserID, 10), Type: e.Type,
		Amount: e.Amount, BalanceAfter: e.BalanceAfter, RefID: e.RefID, CreatedAt: e.CreatedAt,
	})
}
