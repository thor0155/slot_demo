// Package settingd stores runtime settings as JSON values by key.
package settingd

import (
	"time"

	"slotdemo/game/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewSettingDao)

type SettingDao interface {
	All(db *gorm.DB) ([]*entity.Setting, error)
	Put(db *gorm.DB, key, value string) error
}

type settingDao struct{}

func NewSettingDao() SettingDao { return &settingDao{} }

func (*settingDao) All(db *gorm.DB) ([]*entity.Setting, error) {
	var list []*entity.Setting
	return list, errors.WithStack(db.Find(&list).Error)
}

func (*settingDao) Put(db *gorm.DB, key, value string) error {
	return errors.WithStack(db.Clauses(clause.OnConflict{UpdateAll: true}).
		Create(&entity.Setting{Key: key, Value: value, UpdatedAt: time.Now()}).Error)
}
