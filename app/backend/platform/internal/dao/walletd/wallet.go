// Package walletd reads and writes wallets and the wallet ledger.
package walletd

import (
	"time"

	"slotdemo/platform/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/utils/gormtool"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewWalletDao)

// LedgerFilter selects ledger entries; zero fields match everything.
type LedgerFilter struct {
	UserID uint64
	Type   string
	From   *time.Time
	To     *time.Time
	Offset int
	Limit  int
}

type WalletDao interface {
	Find(db *gorm.DB, userID uint64) (*entity.Wallet, error)
	FindForUpdate(tx *gorm.DB, userID uint64) (*entity.Wallet, error)
	// CreateIfMissing inserts the wallet unless it exists; reports whether it inserted.
	CreateIfMissing(tx *gorm.DB, w *entity.Wallet) (bool, error)
	UpdateBalance(tx *gorm.DB, userID uint64, balance int64) error
	AddEntry(tx *gorm.DB, e *entity.LedgerEntry) error
	FindEntryByKey(db *gorm.DB, key string) (*entity.LedgerEntry, error)
	ListEntries(db *gorm.DB, f LedgerFilter) ([]*entity.LedgerEntry, int64, error)
}

type walletDao struct{}

func NewWalletDao() WalletDao { return &walletDao{} }

func (*walletDao) Find(db *gorm.DB, userID uint64) (*entity.Wallet, error) {
	return gormtool.Take[entity.Wallet](db.Where("user_id = ?", userID))
}

func (*walletDao) FindForUpdate(tx *gorm.DB, userID uint64) (*entity.Wallet, error) {
	return gormtool.Take[entity.Wallet](tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", userID))
}

func (*walletDao) CreateIfMissing(tx *gorm.DB, w *entity.Wallet) (bool, error) {
	res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(w)
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*walletDao) UpdateBalance(tx *gorm.DB, userID uint64, balance int64) error {
	return errors.WithStack(tx.Model(&entity.Wallet{}).Where("user_id = ?", userID).
		Updates(map[string]any{"balance": balance, "version": gorm.Expr("version + 1"), "updated_at": time.Now()}).Error)
}

func (*walletDao) AddEntry(tx *gorm.DB, e *entity.LedgerEntry) error {
	return errors.WithStack(tx.Create(e).Error)
}

func (*walletDao) FindEntryByKey(db *gorm.DB, key string) (*entity.LedgerEntry, error) {
	return gormtool.Take[entity.LedgerEntry](db.Where("idempotency_key = ?", key))
}

func (*walletDao) ListEntries(db *gorm.DB, f LedgerFilter) ([]*entity.LedgerEntry, int64, error) {
	q := db.Model(&entity.LedgerEntry{})
	if f.UserID != 0 {
		q = q.Where("user_id = ?", f.UserID)
	}
	if f.Type != "" {
		q = q.Where("type = ?", f.Type)
	}
	if f.From != nil {
		q = q.Where("created_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("created_at < ?", *f.To)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, errors.WithStack(err)
	}
	var list []*entity.LedgerEntry
	err := q.Order("id DESC").Offset(f.Offset).Limit(f.Limit).Find(&list).Error
	return list, total, errors.WithStack(err)
}
