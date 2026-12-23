// Package events defines the NATS events of the game service and writes them
// to the transactional outbox, which go-framework's outbox.Worker publishes.
package events

import (
	"encoding/json"
	"time"

	"slotdemo/game/internal/config"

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

// Subjects. Wallet events are platform's (platform.wallet.changed).
const (
	RoundSettled = "game.round.settled"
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

// ProvideWorker publishes every outbox topic to NATS JetStream (the GAME
// stream; streams are infrastructure, see app/infra/nats). Message IDs are
// prefixed "game", so the stream drops a message published twice. It is a
// lifecycle server.
func ProvideWorker(cfg *config.Config, store *outbox.Store, mysql db.MysqlDB, nats mq.NatsMQ, tr tracing.Provider,
	logger *zap.Logger) *outbox.Worker {
	return outbox.NewWorker(store, outbox.Config{Interval: cfg.OutboxInterval}, mysql.Session,
		outbox.JetStreamHandler(nats, tr, "game", 0), logger)
}
