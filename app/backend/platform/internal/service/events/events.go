// Package events defines the NATS events of the platform service and writes
// them to the transactional outbox (see service/outbox for publishing).
package events

import (
	"encoding/json"
	"strconv"
	"time"

	"slotdemo/platform/internal/dao/outboxd"
	"slotdemo/platform/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewWriter)

// WalletChanged is published once per ledger entry. Game forwards top-ups
// and admin adjustments to the player's WebSocket as BalanceUpdate.
const WalletChanged = "platform.wallet.changed"

// WalletChangedEvent is one ledger entry. Delivery is at least once:
// consumers deduplicate by LedgerID.
type WalletChangedEvent struct {
	LedgerID     string    `json:"ledger_id"`
	UserID       string    `json:"user_id"`
	Type         string    `json:"type"`
	Amount       int64     `json:"amount"`
	BalanceAfter int64     `json:"balance_after"`
	RefType      string    `json:"ref_type"`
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
		Amount: e.Amount, BalanceAfter: e.BalanceAfter, RefType: e.RefType, RefID: e.RefID, CreatedAt: e.CreatedAt,
	})
}
