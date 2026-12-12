// Package events defines the NATS events of the game service and writes them
// to the transactional outbox, which go-framework's outbox.Worker publishes.
package events

import (
	"time"

	"slotdemo/game/internal/config"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/mq"
	"github.com/thor0155/go-framework/outbox"
	"go.uber.org/zap"
)

var ProvideSet = wire.NewSet(NewWriter, ProvideWorker)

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
// event exists if and only if the business change committed. Add encodes the
// payload as JSON.
type Writer struct{ *outbox.Store }

func NewWriter() *Writer { return &Writer{Store: outbox.NewStore(outbox.DefaultTable)} }

// ProvideWorker publishes the outbox to NATS. It is a lifecycle server.
func ProvideWorker(cfg *config.Config, mysql db.MysqlDB, nats mq.NatsMQ, logger *zap.Logger) *outbox.Worker {
	return outbox.NewWorker(outbox.Config{Interval: cfg.OutboxInterval}, mysql.Session, outbox.NATS(nats), logger)
}
