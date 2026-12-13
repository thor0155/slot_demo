package auditd

import (
	"time"

	"slotdemo/admin/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewAuditDao)

// Filter narrows the audit log; zero fields match everything.
type Filter struct {
	AdminID    uint64
	Action     string
	TargetType string
	TargetID   string
	From, To   *time.Time
}

type AuditDao interface {
	Create(db *gorm.DB, l *entity.AuditLog) error
	// List returns a page of entries matching f, newest first, and the total.
	List(db *gorm.DB, f Filter, offset, limit int) ([]*entity.AuditLog, int64, error)
	// HasAfter reports whether an entry of action on the target holds value
	// (a string) at the JSON path of its after.
	HasAfter(db *gorm.DB, action, targetType, targetID, path, value string) (bool, error)
}

type auditDao struct{}

func NewAuditDao() AuditDao { return &auditDao{} }

func (*auditDao) Create(db *gorm.DB, l *entity.AuditLog) error {
	return errors.WithStack(db.Create(l).Error)
}

func (*auditDao) List(db *gorm.DB, f Filter, offset, limit int) ([]*entity.AuditLog, int64, error) {
	q := db.Model(&entity.AuditLog{})
	if f.AdminID != 0 {
		q = q.Where("admin_id = ?", f.AdminID)
	}
	if f.Action != "" {
		q = q.Where("action = ?", f.Action)
	}
	if f.TargetType != "" {
		q = q.Where("target_type = ?", f.TargetType)
	}
	if f.TargetID != "" {
		q = q.Where("target_id = ?", f.TargetID)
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
	var list []*entity.AuditLog
	err := q.Order("id DESC").Offset(offset).Limit(limit).Find(&list).Error
	return list, total, errors.WithStack(err)
}

func (*auditDao) HasAfter(db *gorm.DB, action, targetType, targetID, path, value string) (bool, error) {
	var n int64
	err := db.Model(&entity.AuditLog{}).
		Where("target_id = ? AND target_type = ? AND action = ? AND JSON_UNQUOTE(JSON_EXTRACT(`after`, ?)) = ?",
			targetID, targetType, action, path, value).
		Limit(1).Count(&n).Error
	return n > 0, errors.WithStack(err)
}
