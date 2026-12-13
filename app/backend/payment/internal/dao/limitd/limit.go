// Package limitd reads and writes players' deposit limits.
package limitd

import (
	"time"

	"slotdemo/payment/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewLimitDao)

type LimitDao interface {
	// Lock returns the player's limits row locked for the transaction,
	// creating an empty one (no limits of their own) first. Every order and
	// limit change of the player takes this lock, so two orders at once
	// cannot both fit the same room under a limit.
	Lock(tx *gorm.DB, userID uint64) (*entity.DepositLimit, error)
	Save(tx *gorm.DB, l *entity.DepositLimit) error
}

type limitDao struct{}

func NewLimitDao() LimitDao { return &limitDao{} }

func (*limitDao) Lock(tx *gorm.DB, userID uint64) (*entity.DepositLimit, error) {
	err := tx.Clauses(clause.OnConflict{DoNothing: true}).
		Create(&entity.DepositLimit{UserID: userID, UpdatedAt: time.Now()}).Error
	if err != nil {
		return nil, errors.WithStack(err)
	}
	var l entity.DepositLimit
	err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", userID).Take(&l).Error
	return &l, errors.WithStack(err)
}

func (*limitDao) Save(tx *gorm.DB, l *entity.DepositLimit) error {
	return errors.WithStack(tx.Save(l).Error)
}
