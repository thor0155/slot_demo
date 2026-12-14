package userd

import (
	"strconv"
	"strings"

	"slotdemo/auth/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ListFilter struct {
	Keyword string
	Status  string
	IDs     []uint64 // only these users, when not empty
	Offset  int
	Limit   int
}

type UserDao interface {
	FindByEmail(db *gorm.DB, email string) (*entity.User, error)
	FindByEmailForUpdate(tx *gorm.DB, email string) (*entity.User, error)
	FindByID(db *gorm.DB, id uint64) (*entity.User, error)
	FindByIDForUpdate(tx *gorm.DB, id uint64) (*entity.User, error)
	Create(db *gorm.DB, u *entity.User) error
	Update(db *gorm.DB, id uint64, values map[string]any) error
	IncrementTokenVersion(tx *gorm.DB, id uint64) (uint32, error)
	List(db *gorm.DB, f ListFilter) ([]*entity.User, int64, error)
}

type userDao struct{}

func NewUserDao() UserDao { return &userDao{} }

// first returns (nil, nil) when no row matches.
func first(q *gorm.DB) (*entity.User, error) {
	var u entity.User
	err := q.Take(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &u, nil
}

func (*userDao) FindByEmail(db *gorm.DB, email string) (*entity.User, error) {
	return first(db.Where("email = ?", email))
}

func (*userDao) FindByEmailForUpdate(tx *gorm.DB, email string) (*entity.User, error) {
	return first(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("email = ?", email))
}

func (*userDao) FindByID(db *gorm.DB, id uint64) (*entity.User, error) {
	return first(db.Where("id = ?", id))
}

func (*userDao) FindByIDForUpdate(tx *gorm.DB, id uint64) (*entity.User, error) {
	return first(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id))
}

func (*userDao) Create(db *gorm.DB, u *entity.User) error {
	return errors.WithStack(db.Create(u).Error)
}

func (*userDao) Update(db *gorm.DB, id uint64, values map[string]any) error {
	return errors.WithStack(db.Model(&entity.User{}).Where("id = ?", id).Updates(values).Error)
}

func (d *userDao) IncrementTokenVersion(tx *gorm.DB, id uint64) (uint32, error) {
	if err := tx.Model(&entity.User{}).Where("id = ?", id).
		UpdateColumn("token_version", gorm.Expr("token_version + 1")).Error; err != nil {
		return 0, errors.WithStack(err)
	}
	var tv uint32
	err := tx.Model(&entity.User{}).Where("id = ?", id).Pluck("token_version", &tv).Error
	return tv, errors.WithStack(err)
}

func (*userDao) List(db *gorm.DB, f ListFilter) ([]*entity.User, int64, error) {
	q := db.Model(&entity.User{})
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if len(f.IDs) > 0 {
		q = q.Where("id IN ?", f.IDs)
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		like := "%" + escapeLike(kw) + "%"
		if id, err := strconv.ParseUint(kw, 10, 64); err == nil {
			q = q.Where("id = ? OR email LIKE ? OR nickname LIKE ?", id, like, like)
		} else {
			q = q.Where("email LIKE ? OR nickname LIKE ?", like, like)
		}
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, errors.WithStack(err)
	}
	var users []*entity.User
	err := q.Order("id DESC").Offset(f.Offset).Limit(f.Limit).Find(&users).Error
	return users, total, errors.WithStack(err)
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
