// Package outbox publishes the events written to the outbox table to NATS.
// Delivery is at least once: an event is marked published only after NATS
// accepted it, so a crash in between publishes it again. Consumers
// deduplicate by the IDs in the payload.
package outbox

import (
	"context"
	"time"

	"slotdemo/platform/internal/config"
	"slotdemo/platform/internal/dao/outboxd"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/mq"
	"github.com/thor0155/go-framework/ticker"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewWorker)

const batchSize = 100

// Worker polls the outbox; it runs as a lifecycle server.
type Worker struct {
	*ticker.Loop
	mysql  db.MysqlDB
	nats   mq.NatsMQ
	dao    outboxd.OutboxDao
	logger *zap.Logger
}

func NewWorker(cfg *config.Config, mysql db.MysqlDB, nats mq.NatsMQ, dao outboxd.OutboxDao, logger *zap.Logger) *Worker {
	w := &Worker{mysql: mysql, nats: nats, dao: dao, logger: logger.Named("outbox")}
	w.Loop = ticker.New("outbox-worker", cfg.OutboxInterval, w.drain)
	return w
}

// drain publishes batches while full ones come back.
func (w *Worker) drain(ctx context.Context) {
	for {
		n, err := w.publishBatch(ctx)
		if err != nil {
			w.logger.Warn("publish outbox", zap.Error(err))
		}
		if err != nil || n < batchSize {
			return
		}
	}
}

// publishBatch publishes up to batchSize pending events and returns how many.
func (w *Worker) publishBatch(ctx context.Context) (int, error) {
	n := 0
	err := w.mysql.Session().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		list, err := w.dao.LockPending(tx, batchSize)
		if err != nil || len(list) == 0 {
			return err
		}
		conn := w.nats.Conn()
		ids := make([]uint64, 0, len(list))
		for _, e := range list {
			if err := conn.Publish(e.Topic, []byte(e.Payload)); err != nil {
				break // keep what was sent; the rest retries next tick
			}
			ids = append(ids, e.ID)
		}
		if len(ids) == 0 {
			return errors.New("nats publish failed")
		}
		// wait until NATS has the messages before marking them published
		if err := conn.FlushTimeout(2 * time.Second); err != nil {
			return errors.Wrap(err, "nats flush")
		}
		n = len(ids)
		return w.dao.MarkPublished(tx, ids, time.Now())
	})
	return n, err
}
