// Package resetd stores support TOTP resets by their idempotency key.
package resetd

import (
	"slotdemo/auth/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
)

type TotpResetDao interface {
	// Find returns the reset made with key, or nil.
	Find(db *gorm.DB, key string) (*entity.TotpReset, error)
	// Create records a reset, in its transaction; a key already used fails.
	Create(tx *gorm.DB, r *entity.TotpReset) error
}

type totpResetDao struct{}

func NewTotpResetDao() TotpResetDao { return &totpResetDao{} }

func (*totpResetDao) Find(db *gorm.DB, key string) (*entity.TotpReset, error) {
	var r entity.TotpReset
	err := db.Where("idempotency_key = ?", key).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &r, nil
}

func (*totpResetDao) Create(tx *gorm.DB, r *entity.TotpReset) error {
	return errors.WithStack(tx.Create(r).Error)
}
