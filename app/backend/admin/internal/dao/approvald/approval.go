// Package approvald stores the wallet adjustment requests that wait for a
// second admin.
package approvald

import (
	"time"

	"slotdemo/admin/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewRequestDao)

type RequestDao interface {
	Create(tx *gorm.DB, r *entity.AdjustRequest) error
	// Find returns request id, or nil.
	Find(db *gorm.DB, id uint64) (*entity.AdjustRequest, error)
	// FindByKey returns the request made with the idempotency key, or nil.
	FindByKey(db *gorm.DB, key string) (*entity.AdjustRequest, error)
	// List returns a page of requests in status (any when ""), newest
	// first, and the total. Pending means waiting and not expired at now
	// (approving included); expired is pending past its time.
	List(db *gorm.DB, status string, now time.Time, offset, limit int) ([]*entity.AdjustRequest, int64, error)
	// Claim makes a request approving by admin, for the money to move: one
	// pending and not expired at now, or one left approving (the outcome of
	// its approval unknown) and untouched since before stale. Only one
	// approver at a time holds it; it reports whether this one does.
	Claim(tx *gorm.DB, id, admin uint64, email string, now, stale time.Time) (bool, error)
	// Approve marks an approving request approved with its ledger entry;
	// it reports whether it did.
	Approve(tx *gorm.DB, id uint64, ledgerID string, now time.Time) (bool, error)
	// Release makes an approving request pending again: platform refused,
	// so the money did not move.
	Release(db *gorm.DB, id uint64) error
	// Reject marks a pending request, not expired at now, rejected by admin;
	// it reports whether it did (not one an approver is moving the money
	// of).
	Reject(tx *gorm.DB, id, admin uint64, email, reason string, now time.Time) (bool, error)
}

type requestDao struct{}

func NewRequestDao() RequestDao { return &requestDao{} }

func (*requestDao) Create(tx *gorm.DB, r *entity.AdjustRequest) error {
	return errors.WithStack(tx.Create(r).Error)
}

func take(q *gorm.DB) (*entity.AdjustRequest, error) {
	var r entity.AdjustRequest
	err := q.Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &r, nil
}

func (*requestDao) Find(db *gorm.DB, id uint64) (*entity.AdjustRequest, error) {
	return take(db.Where("id = ?", id))
}

func (*requestDao) FindByKey(db *gorm.DB, key string) (*entity.AdjustRequest, error) {
	return take(db.Where("idempotency_key = ?", key))
}

func (*requestDao) List(db *gorm.DB, status string, now time.Time, offset, limit int) ([]*entity.AdjustRequest, int64, error) {
	q := db.Model(&entity.AdjustRequest{})
	switch status {
	case "":
	case entity.RequestPending:
		q = q.Where("(status = ? AND expires_at > ?) OR status = ?", entity.RequestPending, now, entity.RequestApproving)
	case entity.RequestExpired:
		q = q.Where("status = ? AND expires_at <= ?", entity.RequestPending, now)
	default:
		q = q.Where("status = ?", status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, errors.WithStack(err)
	}
	var list []*entity.AdjustRequest
	err := q.Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&list).Error
	return list, total, errors.WithStack(err)
}

func (*requestDao) Claim(tx *gorm.DB, id, admin uint64, email string, now, stale time.Time) (bool, error) {
	res := tx.Model(&entity.AdjustRequest{}).
		Where("id = ? AND ((status = ? AND expires_at > ?) OR (status = ? AND updated_at <= ?))",
			id, entity.RequestPending, now, entity.RequestApproving, stale).
		Updates(map[string]any{"status": entity.RequestApproving, "decided_by": admin, "decided_by_email": email, "updated_at": now})
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*requestDao) Approve(tx *gorm.DB, id uint64, ledgerID string, now time.Time) (bool, error) {
	res := tx.Model(&entity.AdjustRequest{}).
		Where("id = ? AND status = ?", id, entity.RequestApproving).
		Updates(map[string]any{"status": entity.RequestApproved, "ledger_id": ledgerID, "decided_at": now, "updated_at": now})
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*requestDao) Release(db *gorm.DB, id uint64) error {
	return errors.WithStack(db.Model(&entity.AdjustRequest{}).
		Where("id = ? AND status = ?", id, entity.RequestApproving).
		Updates(map[string]any{"status": entity.RequestPending, "decided_by": nil, "decided_by_email": "", "updated_at": time.Now()}).Error)
}

func (*requestDao) Reject(tx *gorm.DB, id, admin uint64, email, reason string, now time.Time) (bool, error) {
	res := tx.Model(&entity.AdjustRequest{}).
		Where("id = ? AND status = ? AND expires_at > ?", id, entity.RequestPending, now).
		Updates(map[string]any{"status": entity.RequestRejected, "decided_by": admin, "decided_by_email": email,
			"decided_at": now, "decision_reason": reason, "updated_at": now})
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}
