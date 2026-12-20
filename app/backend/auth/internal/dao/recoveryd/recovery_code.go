// Package recoveryd stores the players' TOTP recovery codes (their hashes).
package recoveryd

import (
	"time"

	"slotdemo/auth/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
)

type RecoveryCodeDao interface {
	// Replace drops the player's codes and stores hashes as the new set.
	Replace(tx *gorm.DB, userID uint64, hashes [][]byte) error
	// Use marks the unused code with hash as used, reporting whether there
	// was one: of two requests with the same code, only one gets true.
	Use(db *gorm.DB, userID uint64, hash []byte) (bool, error)
	// CountLeft is the number of unused codes.
	CountLeft(db *gorm.DB, userID uint64) (int, error)
	DeleteAll(db *gorm.DB, userID uint64) error
}

type recoveryCodeDao struct{}

func NewRecoveryCodeDao() RecoveryCodeDao { return &recoveryCodeDao{} }

func (d *recoveryCodeDao) Replace(tx *gorm.DB, userID uint64, hashes [][]byte) error {
	if err := d.DeleteAll(tx, userID); err != nil {
		return err
	}
	now := time.Now()
	rows := make([]*entity.TotpRecoveryCode, len(hashes))
	for i, h := range hashes {
		rows[i] = &entity.TotpRecoveryCode{UserID: userID, CodeHash: h, CreatedAt: now}
	}
	return errors.WithStack(tx.Create(&rows).Error)
}

func (*recoveryCodeDao) Use(db *gorm.DB, userID uint64, hash []byte) (bool, error) {
	res := db.Model(&entity.TotpRecoveryCode{}).
		Where("user_id = ? AND code_hash = ? AND used_at IS NULL", userID, hash).
		Update("used_at", time.Now())
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*recoveryCodeDao) CountLeft(db *gorm.DB, userID uint64) (int, error) {
	var n int64
	err := db.Model(&entity.TotpRecoveryCode{}).Where("user_id = ? AND used_at IS NULL", userID).Count(&n).Error
	return int(n), errors.WithStack(err)
}

func (*recoveryCodeDao) DeleteAll(db *gorm.DB, userID uint64) error {
	return errors.WithStack(db.Where("user_id = ?", userID).Delete(&entity.TotpRecoveryCode{}).Error)
}
