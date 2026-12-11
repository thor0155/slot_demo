// Package outboxd stores events written in business transactions until the
// outbox worker publishes them.
package outboxd

import (
	"time"

	"slotdemo/platform/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewOutboxDao)

type OutboxDao interface {
	Add(tx *gorm.DB, e *entity.Outbox) error
	// LockPending locks up to limit unpublished events, skipping rows another
	// worker holds, so several replicas can run the worker.
	LockPending(tx *gorm.DB, limit int) ([]*entity.Outbox, error)
	MarkPublished(tx *gorm.DB, ids []uint64, at time.Time) error
}

type outboxDao struct{}

func NewOutboxDao() OutboxDao { return &outboxDao{} }

func (*outboxDao) Add(tx *gorm.DB, e *entity.Outbox) error {
	return errors.WithStack(tx.Create(e).Error)
}

func (*outboxDao) LockPending(tx *gorm.DB, limit int) ([]*entity.Outbox, error) {
	var list []*entity.Outbox
	err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
		Where("published_at IS NULL").Order("id").Limit(limit).Find(&list).Error
	return list, errors.WithStack(err)
}

func (*outboxDao) MarkPublished(tx *gorm.DB, ids []uint64, at time.Time) error {
	return errors.WithStack(tx.Model(&entity.Outbox{}).Where("id IN ?", ids).Update("published_at", at).Error)
}
