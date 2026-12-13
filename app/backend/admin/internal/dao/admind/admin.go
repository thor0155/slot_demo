package admind

import (
	"slotdemo/admin/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewAdminDao)

type AdminDao interface {
	Create(db *gorm.DB, a *entity.AdminUser) error
	FindByID(db *gorm.DB, id uint64) (*entity.AdminUser, error)
	FindByIDForUpdate(tx *gorm.DB, id uint64) (*entity.AdminUser, error)
	FindByEmail(db *gorm.DB, email string) (*entity.AdminUser, error)
	Update(db *gorm.DB, id uint64, values map[string]any) error
	IncrementTokenVersion(tx *gorm.DB, id uint64) (uint32, error)
	// List returns a page of admins, newest first, and the total.
	List(db *gorm.DB, offset, limit int) ([]*entity.AdminUser, int64, error)
	// ByIDs returns the admins of ids, by id.
	ByIDs(db *gorm.DB, ids []uint64) (map[uint64]*entity.AdminUser, error)
	// LockActiveSuperAdmins locks and counts the active super admins, so two
	// changes cannot both remove one of the last two.
	LockActiveSuperAdmins(tx *gorm.DB, role string) (int64, error)
	Count(db *gorm.DB) (int64, error)
}

type adminDao struct{}

func NewAdminDao() AdminDao { return &adminDao{} }

func take(q *gorm.DB) (*entity.AdminUser, error) {
	var a entity.AdminUser
	err := q.Take(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &a, errors.WithStack(err)
}

func (*adminDao) Create(db *gorm.DB, a *entity.AdminUser) error {
	return errors.WithStack(db.Create(a).Error)
}

func (*adminDao) FindByID(db *gorm.DB, id uint64) (*entity.AdminUser, error) {
	return take(db.Where("id = ?", id))
}

func (*adminDao) FindByIDForUpdate(tx *gorm.DB, id uint64) (*entity.AdminUser, error) {
	return take(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id))
}

func (*adminDao) FindByEmail(db *gorm.DB, email string) (*entity.AdminUser, error) {
	return take(db.Where("email = ?", email))
}

func (*adminDao) Update(db *gorm.DB, id uint64, values map[string]any) error {
	return errors.WithStack(db.Model(&entity.AdminUser{}).Where("id = ?", id).Updates(values).Error)
}

func (*adminDao) IncrementTokenVersion(tx *gorm.DB, id uint64) (uint32, error) {
	if err := tx.Model(&entity.AdminUser{}).Where("id = ?", id).
		Update("token_version", gorm.Expr("token_version + 1")).Error; err != nil {
		return 0, errors.WithStack(err)
	}
	var tv uint32
	err := tx.Model(&entity.AdminUser{}).Where("id = ?", id).Select("token_version").Scan(&tv).Error
	return tv, errors.WithStack(err)
}

func (*adminDao) List(db *gorm.DB, offset, limit int) ([]*entity.AdminUser, int64, error) {
	var total int64
	if err := db.Model(&entity.AdminUser{}).Count(&total).Error; err != nil {
		return nil, 0, errors.WithStack(err)
	}
	var list []*entity.AdminUser
	err := db.Order("id DESC").Offset(offset).Limit(limit).Find(&list).Error
	return list, total, errors.WithStack(err)
}

func (*adminDao) ByIDs(db *gorm.DB, ids []uint64) (map[uint64]*entity.AdminUser, error) {
	out := map[uint64]*entity.AdminUser{}
	if len(ids) == 0 {
		return out, nil
	}
	var list []*entity.AdminUser
	if err := db.Where("id IN ?", ids).Find(&list).Error; err != nil {
		return nil, errors.WithStack(err)
	}
	for _, a := range list {
		out[a.ID] = a
	}
	return out, nil
}

func (*adminDao) LockActiveSuperAdmins(tx *gorm.DB, role string) (int64, error) {
	var ids []uint64
	err := tx.Model(&entity.AdminUser{}).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("role = ? AND status = ?", role, entity.StatusActive).Pluck("id", &ids).Error
	return int64(len(ids)), errors.WithStack(err)
}

func (*adminDao) Count(db *gorm.DB) (int64, error) {
	var n int64
	err := db.Model(&entity.AdminUser{}).Count(&n).Error
	return n, errors.WithStack(err)
}
