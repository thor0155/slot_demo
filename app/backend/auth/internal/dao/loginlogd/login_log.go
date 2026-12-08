package loginlogd

import (
	"slotdemo/auth/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
)

type LoginLogDao interface {
	Create(db *gorm.DB, l *entity.LoginLog) error
	ListByUser(db *gorm.DB, userID uint64, limit int) ([]*entity.LoginLog, error)
}

type loginLogDao struct{}

func NewLoginLogDao() LoginLogDao { return &loginLogDao{} }

func (*loginLogDao) Create(db *gorm.DB, l *entity.LoginLog) error {
	return errors.WithStack(db.Create(l).Error)
}

func (*loginLogDao) ListByUser(db *gorm.DB, userID uint64, limit int) ([]*entity.LoginLog, error) {
	var logs []*entity.LoginLog
	err := db.Where("user_id = ?", userID).Order("id DESC").Limit(limit).Find(&logs).Error
	return logs, errors.WithStack(err)
}
