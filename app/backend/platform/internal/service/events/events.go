// Package events defines the NATS events of the platform service and writes
// them to the transactional outbox, which go-framework's outbox.Worker
// publishes.
package events

import (
	"strconv"
	"time"

	"slotdemo/platform/internal/config"
	"slotdemo/platform/internal/model/entity"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/mq"
	"github.com/thor0155/go-framework/outbox"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewWriter, ProvideWorker)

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
// event exists if and only if the business change committed. Add encodes the
// payload as JSON.
type Writer struct{ *outbox.Store }

func NewWriter() *Writer { return &Writer{Store: outbox.NewStore(outbox.DefaultTable)} }

// ProvideWorker publishes the outbox to NATS. It is a lifecycle server.
func ProvideWorker(cfg *config.Config, mysql db.MysqlDB, nats mq.NatsMQ, logger *zap.Logger) *outbox.Worker {
	return outbox.NewWorker(outbox.Config{Interval: cfg.OutboxInterval}, mysql.Session, outbox.NATS(nats), logger)
}

// LedgerEntry adds the wallet.changed event of e.
func (w *Writer) LedgerEntry(tx *gorm.DB, e *entity.LedgerEntry) error {
	return w.Add(tx, WalletChanged, WalletChangedEvent{
		LedgerID: strconv.FormatUint(e.ID, 10), UserID: strconv.FormatUint(e.UserID, 10), Type: e.Type,
		Amount: e.Amount, BalanceAfter: e.BalanceAfter, RefType: e.RefType, RefID: e.RefID, CreatedAt: e.CreatedAt,
	})
}
