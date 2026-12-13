// Package providerd reads and writes game providers and the players who
// opened their games.
package providerd

import (
	"time"

	"slotdemo/platform/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/utils/gormtool"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewProviderDao)

type ProviderDao interface {
	List(db *gorm.DB) ([]*entity.Provider, error)
	Find(db *gorm.DB, code string) (*entity.Provider, error)
	// Save inserts the provider or updates its name, status and callback URL.
	Save(db *gorm.DB, p *entity.Provider) error
	// SetSecret stores a sealed secret; it reports whether the provider exists.
	SetSecret(db *gorm.DB, code string, sealed []byte) (bool, error)
	// Delete removes a provider without games; it reports whether one was
	// removed. The links to its players and its callbacks go with it.
	Delete(db *gorm.DB, code string) (bool, error)
	// Link records that the player opened one of the provider's games.
	Link(db *gorm.DB, code string, userID uint64) error
	Linked(db *gorm.DB, code string, userID uint64) (bool, error)
	// LinkedForShare reports whether the player is linked to the provider,
	// holding the link row FOR SHARE until tx ends: a round created in tx
	// cannot race an Unlink.
	LinkedForShare(tx *gorm.DB, code string, userID uint64) (bool, error)
	// Unlink removes the link of a player to a provider unless the player
	// has open rounds on the provider's games; found says whether there was
	// a link, open whether it stayed for that reason. It locks the link row
	// FOR UPDATE first, so a round being created waits or is seen.
	Unlink(db *gorm.DB, code string, userID uint64) (found, open bool, err error)
	// Test players: the only ones test launches are issued for.
	TestPlayers(db *gorm.DB) ([]*entity.TestPlayer, error)
	IsTestPlayer(db *gorm.DB, userID uint64) (bool, error)
	PutTestPlayer(db *gorm.DB, p *entity.TestPlayer) error
	DeleteTestPlayer(db *gorm.DB, userID uint64) (bool, error)
	// Receivers lists the active providers with a callback URL that the
	// player is linked to.
	Receivers(db *gorm.DB, userID uint64) ([]*entity.Provider, error)
}

type providerDao struct{}

func NewProviderDao() ProviderDao { return &providerDao{} }

func (*providerDao) List(db *gorm.DB) ([]*entity.Provider, error) {
	var list []*entity.Provider
	return list, errors.WithStack(db.Order("code").Find(&list).Error)
}

func (*providerDao) Find(db *gorm.DB, code string) (*entity.Provider, error) {
	return gormtool.Take[entity.Provider](db.Where("code = ?", code))
}

func (*providerDao) Save(db *gorm.DB, p *entity.Provider) error {
	return errors.WithStack(db.Clauses(clause.OnConflict{
		DoUpdates: clause.AssignmentColumns([]string{"name", "status", "callback_url", "updated_at"}),
	}).Create(p).Error)
}

func (*providerDao) SetSecret(db *gorm.DB, code string, sealed []byte) (bool, error) {
	res := db.Model(&entity.Provider{}).Where("code = ?", code).
		Updates(map[string]any{"secret_enc": sealed, "updated_at": time.Now()})
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*providerDao) Link(db *gorm.DB, code string, userID uint64) error {
	return errors.WithStack(db.Clauses(clause.OnConflict{DoNothing: true}).
		Create(&entity.ProviderPlayer{ProviderCode: code, UserID: userID, CreatedAt: time.Now()}).Error)
}

func (*providerDao) Linked(db *gorm.DB, code string, userID uint64) (bool, error) {
	var n int64
	err := db.Model(&entity.ProviderPlayer{}).Where("provider_code = ? AND user_id = ?", code, userID).Count(&n).Error
	return n > 0, errors.WithStack(err)
}

func (*providerDao) Delete(db *gorm.DB, code string) (bool, error) {
	var ok bool
	err := db.Transaction(func(tx *gorm.DB) error {
		res := tx.Where("code = ?", code).Delete(&entity.Provider{})
		if res.Error != nil {
			return res.Error
		}
		ok = res.RowsAffected == 1
		if err := tx.Where("provider_code = ?", code).Delete(&entity.ProviderCallback{}).Error; err != nil {
			return err
		}
		return tx.Where("provider_code = ?", code).Delete(&entity.ProviderPlayer{}).Error
	})
	return ok, errors.WithStack(err)
}

func (*providerDao) Receivers(db *gorm.DB, userID uint64) ([]*entity.Provider, error) {
	var list []*entity.Provider
	err := db.Joins("JOIN provider_players pp ON pp.provider_code = providers.code").
		Where("pp.user_id = ? AND providers.status = ? AND providers.callback_url <> ''", userID, entity.ProviderActive).
		Order("providers.code").Find(&list).Error
	return list, errors.WithStack(err)
}

func (*providerDao) LinkedForShare(tx *gorm.DB, code string, userID uint64) (bool, error) {
	var list []*entity.ProviderPlayer
	err := tx.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("provider_code = ? AND user_id = ?", code, userID).Limit(1).Find(&list).Error
	return len(list) == 1, errors.WithStack(err)
}

func (*providerDao) Unlink(db *gorm.DB, code string, userID uint64) (found, open bool, err error) {
	err = db.Transaction(func(tx *gorm.DB) error {
		var list []*entity.ProviderPlayer
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("provider_code = ? AND user_id = ?", code, userID).Limit(1).Find(&list).Error
		if err != nil || len(list) == 0 {
			return err
		}
		found = true
		var n int64
		err = tx.Model(&entity.Round{}).Joins("JOIN games g ON g.code = rounds.game_code").
			Where("g.provider_code = ? AND rounds.user_id = ? AND rounds.status = ?", code, userID, entity.RoundOpen).
			Count(&n).Error
		if err != nil || n > 0 {
			open = n > 0
			return err
		}
		return tx.Where("provider_code = ? AND user_id = ?", code, userID).Delete(&entity.ProviderPlayer{}).Error
	})
	return found, open, errors.WithStack(err)
}

func (*providerDao) TestPlayers(db *gorm.DB) ([]*entity.TestPlayer, error) {
	var list []*entity.TestPlayer
	return list, errors.WithStack(db.Order("user_id").Find(&list).Error)
}

func (*providerDao) IsTestPlayer(db *gorm.DB, userID uint64) (bool, error) {
	var n int64
	err := db.Model(&entity.TestPlayer{}).Where("user_id = ?", userID).Count(&n).Error
	return n > 0, errors.WithStack(err)
}

func (*providerDao) PutTestPlayer(db *gorm.DB, p *entity.TestPlayer) error {
	return errors.WithStack(db.Clauses(clause.OnConflict{
		DoUpdates: clause.AssignmentColumns([]string{"operator", "note"}),
	}).Create(p).Error)
}

func (*providerDao) DeleteTestPlayer(db *gorm.DB, userID uint64) (bool, error) {
	res := db.Where("user_id = ?", userID).Delete(&entity.TestPlayer{})
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}
