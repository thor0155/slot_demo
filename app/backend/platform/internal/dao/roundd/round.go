// Package roundd reads and writes game rounds and their transactions.
package roundd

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

var ProvideSet = wire.NewSet(NewRoundDao)

// ErrDuplicate is returned by AddTx when the transaction ID, or the debit a
// rollback reverses, is already taken: by another player's call, since the
// caller checked its own under the wallet lock.
var ErrDuplicate = errors.New("duplicate round transaction")

// RoundFilter selects a player's rounds; zero fields match everything.
type RoundFilter struct {
	UserID uint64
	From   *time.Time
	To     *time.Time
	Offset int
	Limit  int
}

type RoundDao interface {
	// List lists rounds, newest first, with the total count.
	List(db *gorm.DB, f RoundFilter) ([]*entity.Round, int64, error)
	// CreateIfMissing inserts the round unless (game_code, round_id) exists;
	// reports whether it inserted. An insert racing another transaction's
	// waits for it on the unique key.
	CreateIfMissing(tx *gorm.DB, r *entity.Round) (bool, error)
	FindForUpdate(tx *gorm.DB, gameCode, roundID string) (*entity.Round, error)
	Save(tx *gorm.DB, r *entity.Round) error
	FindTx(db *gorm.DB, gameCode, txID string) (*entity.RoundTx, error)
	// FindRollbackOf returns the rollback of the debit refTxID, if any.
	FindRollbackOf(db *gorm.DB, gameCode, refTxID string) (*entity.RoundTx, error)
	AddTx(tx *gorm.DB, t *entity.RoundTx) error
}

type roundDao struct{}

func NewRoundDao() RoundDao { return &roundDao{} }

func (*roundDao) List(db *gorm.DB, f RoundFilter) ([]*entity.Round, int64, error) {
	q := db.Model(&entity.Round{})
	if f.UserID != 0 {
		q = q.Where("user_id = ?", f.UserID)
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
	var list []*entity.Round
	err := q.Order("id DESC").Offset(f.Offset).Limit(f.Limit).Find(&list).Error
	return list, total, errors.WithStack(err)
}

func (*roundDao) CreateIfMissing(tx *gorm.DB, r *entity.Round) (bool, error) {
	res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(r)
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*roundDao) FindForUpdate(tx *gorm.DB, gameCode, roundID string) (*entity.Round, error) {
	return gormtool.Take[entity.Round](tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("game_code = ? AND round_id = ?", gameCode, roundID))
}

func (*roundDao) Save(tx *gorm.DB, r *entity.Round) error {
	return errors.WithStack(tx.Save(r).Error)
}

func (*roundDao) FindTx(db *gorm.DB, gameCode, txID string) (*entity.RoundTx, error) {
	return gormtool.Take[entity.RoundTx](db.Where("game_code = ? AND tx_id = ?", gameCode, txID))
}

func (*roundDao) FindRollbackOf(db *gorm.DB, gameCode, refTxID string) (*entity.RoundTx, error) {
	return gormtool.Take[entity.RoundTx](db.Where("game_code = ? AND ref_tx_id = ?", gameCode, refTxID))
}

func (*roundDao) AddTx(tx *gorm.DB, t *entity.RoundTx) error {
	err := tx.Create(t).Error
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1062 {
		return ErrDuplicate
	}
	return errors.WithStack(err)
}
