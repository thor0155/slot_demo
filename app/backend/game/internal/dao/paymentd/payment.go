// Package paymentd reads and writes payment orders.
package paymentd

import (
	"time"

	"slotdemo/game/internal/dao/daoutil"
	"slotdemo/game/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewPaymentDao)

type PaymentDao interface {
	Create(db *gorm.DB, o *entity.PaymentOrder) error
	FindByID(db *gorm.DB, id uint64) (*entity.PaymentOrder, error)
	FindForUpdate(tx *gorm.DB, id uint64) (*entity.PaymentOrder, error)
	Update(tx *gorm.DB, id uint64, values map[string]any) error
	ListByUser(db *gorm.DB, userID uint64, offset, limit int) ([]*entity.PaymentOrder, int64, error)
	// ExpirePending marks pending orders created before cutoff as expired.
	ExpirePending(db *gorm.DB, cutoff time.Time) (int64, error)
}

type paymentDao struct{}

func NewPaymentDao() PaymentDao { return &paymentDao{} }

func (*paymentDao) Create(db *gorm.DB, o *entity.PaymentOrder) error {
	return errors.WithStack(db.Create(o).Error)
}

func (*paymentDao) FindByID(db *gorm.DB, id uint64) (*entity.PaymentOrder, error) {
	return daoutil.Take[entity.PaymentOrder](db.Where("id = ?", id))
}

func (*paymentDao) FindForUpdate(tx *gorm.DB, id uint64) (*entity.PaymentOrder, error) {
	return daoutil.Take[entity.PaymentOrder](tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id))
}

func (*paymentDao) Update(tx *gorm.DB, id uint64, values map[string]any) error {
	values["updated_at"] = time.Now()
	return errors.WithStack(tx.Model(&entity.PaymentOrder{}).Where("id = ?", id).Updates(values).Error)
}

func (*paymentDao) ListByUser(db *gorm.DB, userID uint64, offset, limit int) ([]*entity.PaymentOrder, int64, error) {
	q := db.Model(&entity.PaymentOrder{}).Where("user_id = ?", userID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, errors.WithStack(err)
	}
	var list []*entity.PaymentOrder
	err := q.Order("id DESC").Offset(offset).Limit(limit).Find(&list).Error
	return list, total, errors.WithStack(err)
}

func (*paymentDao) ExpirePending(db *gorm.DB, cutoff time.Time) (int64, error) {
	res := db.Model(&entity.PaymentOrder{}).
		Where("status = ? AND created_at < ?", entity.OrderPending, cutoff).
		Updates(map[string]any{"status": entity.OrderExpired, "updated_at": time.Now()})
	return res.RowsAffected, errors.WithStack(res.Error)
}
