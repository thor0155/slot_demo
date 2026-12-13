package tokend

import (
	"time"

	"slotdemo/admin/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type RefreshTokenDao interface {
	Create(db *gorm.DB, t *entity.AdminRefreshToken) error
	FindByHashForUpdate(tx *gorm.DB, hash []byte) (*entity.AdminRefreshToken, error)
	FindByHash(db *gorm.DB, hash []byte) (*entity.AdminRefreshToken, error)
	MarkReplaced(tx *gorm.DB, id, replacedBy uint64, now time.Time) error
	RevokeFamily(db *gorm.DB, familyID string, now time.Time) error
	RevokeAllForAdmin(db *gorm.DB, adminID uint64, now time.Time) error
}

type refreshTokenDao struct{}

func NewRefreshTokenDao() RefreshTokenDao { return &refreshTokenDao{} }

func (*refreshTokenDao) Create(db *gorm.DB, t *entity.AdminRefreshToken) error {
	return errors.WithStack(db.Create(t).Error)
}

func find(q *gorm.DB, hash []byte) (*entity.AdminRefreshToken, error) {
	var t entity.AdminRefreshToken
	err := q.Where("token_hash = ?", hash).Take(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &t, errors.WithStack(err)
}

func (*refreshTokenDao) FindByHashForUpdate(tx *gorm.DB, hash []byte) (*entity.AdminRefreshToken, error) {
	return find(tx.Clauses(clause.Locking{Strength: "UPDATE"}), hash)
}

func (*refreshTokenDao) FindByHash(db *gorm.DB, hash []byte) (*entity.AdminRefreshToken, error) {
	return find(db, hash)
}

func (*refreshTokenDao) MarkReplaced(tx *gorm.DB, id, replacedBy uint64, now time.Time) error {
	return errors.WithStack(tx.Model(&entity.AdminRefreshToken{}).Where("id = ?", id).
		Updates(map[string]any{"revoked_at": now, "replaced_by": replacedBy}).Error)
}

func (*refreshTokenDao) RevokeFamily(db *gorm.DB, familyID string, now time.Time) error {
	return errors.WithStack(db.Model(&entity.AdminRefreshToken{}).
		Where("family_id = ? AND revoked_at IS NULL", familyID).Update("revoked_at", now).Error)
}

func (*refreshTokenDao) RevokeAllForAdmin(db *gorm.DB, adminID uint64, now time.Time) error {
	return errors.WithStack(db.Model(&entity.AdminRefreshToken{}).
		Where("admin_id = ? AND revoked_at IS NULL", adminID).Update("revoked_at", now).Error)
}
