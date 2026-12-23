// Package events defines the NATS events of the platform service and writes
// them to the transactional outbox, which go-framework's outbox.Worker
// publishes.
package events

import (
	"encoding/json"
	"strconv"
	"time"

	"slotdemo/platform/internal/config"
	"slotdemo/platform/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/mq"
	"github.com/thor0155/go-framework/outbox"
	"github.com/thor0155/go-framework/tracing"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(ProvideStore, NewWriter, ProvideWorker)

// Subjects.
const (
	// WalletChanged is published once per ledger entry.
	WalletChanged = "platform.wallet.changed"
	// RoundClosed is published once per round when it closes: a settle, or
	// a final credit. admin's live dashboard counts it.
	RoundClosed = "platform.round.closed"
)

// RoundClosedEvent is a closed round: its net bet (debits minus rolled back
// debits) and total win. Delivery is at least once: consumers deduplicate
// by (GameCode, RoundID).
type RoundClosedEvent struct {
	GameCode string    `json:"game_code"`
	RoundID  string    `json:"round_id"`
	UserID   string    `json:"user_id"`
	Bet      int64     `json:"bet"`
	Win      int64     `json:"win"`
	ClosedAt time.Time `json:"closed_at"`
}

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
// event exists if and only if the business change committed. Payloads are
// JSON: that is what every consumer of these subjects decodes.
type Writer struct{ store *outbox.Store }

// ProvideStore is the service's outbox table, shared by the Writer and the
// Worker.
func ProvideStore(tr tracing.Propagator) *outbox.Store {
	return outbox.NewStore(outbox.DefaultTable, tr)
}

func NewWriter(store *outbox.Store) *Writer { return &Writer{store: store} }

func (w *Writer) Add(tx *gorm.DB, topic string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return errors.WithStack(err)
	}
	return w.store.Add(tx, topic, b)
}

// ProvideWorker publishes every outbox topic to NATS JetStream (the PLATFORM
// stream; streams are infrastructure, see app/infra/nats). Message IDs are
// prefixed "platform", so the stream drops a message published twice. It is a
// lifecycle server.
func ProvideWorker(cfg *config.Config, store *outbox.Store, mysql db.MysqlDB, nats mq.NatsMQ, tr tracing.Provider,
	logger *zap.Logger) *outbox.Worker {
	return outbox.NewWorker(store, outbox.Config{Interval: cfg.OutboxInterval}, mysql.Session,
		outbox.JetStreamHandler(nats, tr, "platform", 0), logger)
}

// LedgerEntry adds the wallet.changed event of e.
func (w *Writer) LedgerEntry(tx *gorm.DB, e *entity.LedgerEntry) error {
	return w.Add(tx, WalletChanged, WalletChangedEvent{
		LedgerID: strconv.FormatUint(e.ID, 10), UserID: strconv.FormatUint(e.UserID, 10), Type: e.Type,
		Amount: e.Amount, BalanceAfter: e.BalanceAfter, RefType: e.RefType, RefID: e.RefID, CreatedAt: e.CreatedAt,
	})
}

// RoundClosed adds the round.closed event of r.
func (w *Writer) RoundClosed(tx *gorm.DB, r *entity.Round) error {
	return w.Add(tx, RoundClosed, RoundClosedEvent{GameCode: r.GameCode, RoundID: r.RoundID,
		UserID: strconv.FormatUint(r.UserID, 10), Bet: r.Bet, Win: r.Win, ClosedAt: r.UpdatedAt})
}
