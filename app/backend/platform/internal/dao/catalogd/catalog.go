// Package catalogd reads and writes the game catalog and announcements.
package catalogd

import (
	"time"

	"slotdemo/platform/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/go-sql-driver/mysql"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/utils/gormtool"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewCatalogDao)

type CatalogDao interface {
	// ListGames lists games by sort, then code; hidden ones only if asked.
	ListGames(db *gorm.DB, withHidden bool) ([]*entity.Game, error)
	FindGame(db *gorm.DB, code string) (*entity.Game, error)
	// ProviderGames lists a provider's games by code, hidden ones included.
	ProviderGames(db *gorm.DB, provider string) ([]*entity.Game, error)
	// InsertGame adds the game and reports false if its code is taken.
	InsertGame(db *gorm.DB, g *entity.Game) (bool, error)
	// UpdateGame sets the given columns of the game only if it belongs to
	// the provider. Read the game again to see what it holds: an update that
	// changes nothing affects no rows either.
	UpdateGame(db *gorm.DB, code, provider string, cols map[string]any) error
	// DeleteGame reports whether a game was deleted.
	DeleteGame(db *gorm.DB, code string) (bool, error)
	// FindGameForUpdate locks the game's row (in db's transaction).
	FindGameForUpdate(db *gorm.DB, code string) (*entity.Game, error)
	// PutIcon adds or replaces the game's icon.
	PutIcon(db *gorm.DB, icon *entity.GameIcon) error
	FindIcon(db *gorm.DB, code string) (*entity.GameIcon, error)
	DeleteIcon(db *gorm.DB, code string) error
	// ListAnnouncements lists announcements by sort, newest first within a
	// sort; with at set, only those shown at that time.
	ListAnnouncements(db *gorm.DB, at *time.Time) ([]*entity.Announcement, error)
	FindAnnouncement(db *gorm.DB, id uint64) (*entity.Announcement, error)
	SaveAnnouncement(db *gorm.DB, a *entity.Announcement) error
	// CreateAnnouncement inserts a; ErrDuplicateKey when its idempotency key
	// is taken.
	CreateAnnouncement(db *gorm.DB, a *entity.Announcement) error
	FindAnnouncementByKey(db *gorm.DB, key string) (*entity.Announcement, error)
	DeleteAnnouncement(db *gorm.DB, id uint64) (bool, error)
}

type catalogDao struct{}

func NewCatalogDao() CatalogDao { return &catalogDao{} }

func (*catalogDao) ListGames(db *gorm.DB, withHidden bool) ([]*entity.Game, error) {
	q := db.Order("sort, code")
	if !withHidden {
		q = q.Where("status <> ?", entity.GameHidden)
	}
	var list []*entity.Game
	return list, errors.WithStack(q.Find(&list).Error)
}

func (*catalogDao) FindGame(db *gorm.DB, code string) (*entity.Game, error) {
	return gormtool.Take[entity.Game](db.Where("code = ?", code))
}

func (*catalogDao) ProviderGames(db *gorm.DB, provider string) ([]*entity.Game, error) {
	var list []*entity.Game
	return list, errors.WithStack(db.Where("provider_code = ?", provider).Order("code").Find(&list).Error)
}

func (*catalogDao) InsertGame(db *gorm.DB, g *entity.Game) (bool, error) {
	res := db.Clauses(clause.OnConflict{DoNothing: true}).Create(g)
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*catalogDao) UpdateGame(db *gorm.DB, code, provider string, cols map[string]any) error {
	return errors.WithStack(db.Model(&entity.Game{}).
		Where("code = ? AND provider_code = ?", code, provider).Updates(cols).Error)
}

func (*catalogDao) DeleteGame(db *gorm.DB, code string) (bool, error) {
	res := db.Where("code = ?", code).Delete(&entity.Game{})
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*catalogDao) FindGameForUpdate(db *gorm.DB, code string) (*entity.Game, error) {
	return gormtool.Take[entity.Game](db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("code = ?", code))
}

func (*catalogDao) PutIcon(db *gorm.DB, icon *entity.GameIcon) error {
	return errors.WithStack(db.Clauses(clause.OnConflict{UpdateAll: true}).Create(icon).Error)
}

func (*catalogDao) FindIcon(db *gorm.DB, code string) (*entity.GameIcon, error) {
	return gormtool.Take[entity.GameIcon](db.Where("game_code = ?", code))
}

func (*catalogDao) DeleteIcon(db *gorm.DB, code string) error {
	return errors.WithStack(db.Where("game_code = ?", code).Delete(&entity.GameIcon{}).Error)
}

func (*catalogDao) ListAnnouncements(db *gorm.DB, at *time.Time) ([]*entity.Announcement, error) {
	q := db.Order("sort, id DESC")
	if at != nil {
		q = q.Where("(starts_at IS NULL OR starts_at <= ?) AND (ends_at IS NULL OR ends_at > ?)", *at, *at)
	}
	var list []*entity.Announcement
	return list, errors.WithStack(q.Find(&list).Error)
}

func (*catalogDao) FindAnnouncement(db *gorm.DB, id uint64) (*entity.Announcement, error) {
	return gormtool.Take[entity.Announcement](db.Where("id = ?", id))
}

func (*catalogDao) SaveAnnouncement(db *gorm.DB, a *entity.Announcement) error {
	return errors.WithStack(db.Save(a).Error)
}

// ErrDuplicateKey: another announcement holds the idempotency key.
var ErrDuplicateKey = errors.New("duplicate announcement idempotency key")

func (*catalogDao) CreateAnnouncement(db *gorm.DB, a *entity.Announcement) error {
	err := db.Create(a).Error
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1062 {
		return ErrDuplicateKey
	}
	return errors.WithStack(err)
}

func (*catalogDao) FindAnnouncementByKey(db *gorm.DB, key string) (*entity.Announcement, error) {
	return gormtool.Take[entity.Announcement](db.Where("idempotency_key = ?", key))
}

func (*catalogDao) DeleteAnnouncement(db *gorm.DB, id uint64) (bool, error) {
	res := db.Where("id = ?", id).Delete(&entity.Announcement{})
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}
