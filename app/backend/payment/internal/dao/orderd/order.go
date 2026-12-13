// Package orderd reads and writes payment orders.
package orderd

import (
	"strings"
	"time"

	"slotdemo/payment/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewOrderDao)

type OrderDao interface {
	Create(db *gorm.DB, o *entity.PaymentOrder) error
	FindByID(db *gorm.DB, id uint64) (*entity.PaymentOrder, error)
	FindForUpdate(tx *gorm.DB, id uint64) (*entity.PaymentOrder, error)
	Update(tx *gorm.DB, id uint64, values map[string]any) error
	ListByUser(db *gorm.DB, userID uint64, offset, limit int) ([]*entity.PaymentOrder, int64, error)
	// List lists every player's orders for admin, newest first.
	List(db *gorm.DB, f Filter) ([]*entity.PaymentOrder, int64, error)
	// ListPendingBefore lists up to limit pending orders created before
	// cutoff, oldest first.
	ListPendingBefore(db *gorm.DB, cutoff time.Time, limit int) ([]*entity.PaymentOrder, error)
	// Expire marks the order expired if it is still pending.
	Expire(db *gorm.DB, id uint64) (bool, error)
	// SumSince sums the amounts of the user's orders created at or after
	// since that are pending, paid or credited (each window of a deposit
	// limit). Pending ones count: they may still be paid.
	SumSince(db *gorm.DB, userID uint64, since time.Time) (int64, error)
	// ClaimDue returns up to limit paid orders due for a credit attempt and
	// pushes their next attempt lease into the future, so another worker
	// (or replica) skips them while this one calls platform.
	ClaimDue(db *gorm.DB, now time.Time, lease time.Duration, limit int) ([]*entity.PaymentOrder, error)
	// MarkCredited moves a paid order to credited; false if it was not paid.
	MarkCredited(db *gorm.DB, id uint64, at time.Time) (bool, error)
	// RecordCreditFailure keeps the order paid and schedules the next attempt.
	RecordCreditFailure(db *gorm.DB, id uint64, attempts int, next time.Time, msg string) error
}

// Filter narrows the admin order list; zero values match everything. The
// time range [From, To) is on created_at.
type Filter struct {
	ID     uint64
	UserID uint64
	Status string
	From   *time.Time
	To     *time.Time
	Offset int
	Limit  int
}

type orderDao struct{}

func NewOrderDao() OrderDao { return &orderDao{} }

func take(q *gorm.DB) (*entity.PaymentOrder, error) {
	var o entity.PaymentOrder
	err := q.Take(&o).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &o, nil
}

func (*orderDao) Create(db *gorm.DB, o *entity.PaymentOrder) error {
	return errors.WithStack(db.Create(o).Error)
}

func (*orderDao) FindByID(db *gorm.DB, id uint64) (*entity.PaymentOrder, error) {
	return take(db.Where("id = ?", id))
}

func (*orderDao) FindForUpdate(tx *gorm.DB, id uint64) (*entity.PaymentOrder, error) {
	return take(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id))
}

func (*orderDao) Update(tx *gorm.DB, id uint64, values map[string]any) error {
	values["updated_at"] = time.Now()
	return errors.WithStack(tx.Model(&entity.PaymentOrder{}).Where("id = ?", id).Updates(values).Error)
}

func (*orderDao) ListByUser(db *gorm.DB, userID uint64, offset, limit int) ([]*entity.PaymentOrder, int64, error) {
	q := db.Model(&entity.PaymentOrder{}).Where("user_id = ?", userID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, errors.WithStack(err)
	}
	var list []*entity.PaymentOrder
	err := q.Order("id DESC").Offset(offset).Limit(limit).Find(&list).Error
	return list, total, errors.WithStack(err)
}

func (*orderDao) List(db *gorm.DB, f Filter) ([]*entity.PaymentOrder, int64, error) {
	q := db.Model(&entity.PaymentOrder{})
	if f.ID != 0 {
		q = q.Where("id = ?", f.ID)
	}
	if f.UserID != 0 {
		q = q.Where("user_id = ?", f.UserID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.From != nil {
		q = q.Where("created_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("created_at < ?", *f.To)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, errors.WithStack(err)
	}
	var list []*entity.PaymentOrder
	err := q.Order("id DESC").Offset(f.Offset).Limit(f.Limit).Find(&list).Error
	return list, total, errors.WithStack(err)
}

func (*orderDao) ListPendingBefore(db *gorm.DB, cutoff time.Time, limit int) ([]*entity.PaymentOrder, error) {
	var list []*entity.PaymentOrder
	err := db.Where("status = ? AND created_at < ?", entity.OrderPending, cutoff).Order("id").Limit(limit).Find(&list).Error
	return list, errors.WithStack(err)
}

func (*orderDao) Expire(db *gorm.DB, id uint64) (bool, error) {
	res := db.Model(&entity.PaymentOrder{}).Where("id = ? AND status = ?", id, entity.OrderPending).
		Updates(map[string]any{"status": entity.OrderExpired, "updated_at": time.Now()})
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*orderDao) SumSince(db *gorm.DB, userID uint64, since time.Time) (int64, error) {
	var sum int64
	err := db.Model(&entity.PaymentOrder{}).Select("COALESCE(SUM(amount), 0)").
		Where("user_id = ? AND created_at >= ? AND status IN ?", userID, since,
			[]string{entity.OrderPending, entity.OrderPaid, entity.OrderCredited}).Scan(&sum).Error
	return sum, errors.WithStack(err)
}

func (*orderDao) ClaimDue(db *gorm.DB, now time.Time, lease time.Duration, limit int) ([]*entity.PaymentOrder, error) {
	var list []*entity.PaymentOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("status = ? AND (next_credit_at IS NULL OR next_credit_at <= ?)", entity.OrderPaid, now).
			Order("id").Limit(limit).Find(&list).Error
		if err != nil || len(list) == 0 {
			return errors.WithStack(err)
		}
		ids := make([]uint64, len(list))
		for i, o := range list {
			ids[i] = o.ID
		}
		return errors.WithStack(tx.Model(&entity.PaymentOrder{}).Where("id IN ?", ids).
			Updates(map[string]any{"next_credit_at": now.Add(lease), "updated_at": now}).Error)
	})
	return list, err
}

func (*orderDao) MarkCredited(db *gorm.DB, id uint64, at time.Time) (bool, error) {
	res := db.Model(&entity.PaymentOrder{}).Where("id = ? AND status = ?", id, entity.OrderPaid).
		Updates(map[string]any{"status": entity.OrderCredited, "credited_at": at, "next_credit_at": nil,
			"credit_error": "", "updated_at": at})
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*orderDao) RecordCreditFailure(db *gorm.DB, id uint64, attempts int, next time.Time, msg string) error {
	if len(msg) > 255 {
		msg = strings.ToValidUTF8(msg[:255], "")
	}
	return errors.WithStack(db.Model(&entity.PaymentOrder{}).Where("id = ? AND status = ?", id, entity.OrderPaid).
		Updates(map[string]any{"credit_attempts": attempts, "next_credit_at": next, "credit_error": msg,
			"updated_at": time.Now()}).Error)
}
