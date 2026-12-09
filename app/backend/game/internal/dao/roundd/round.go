// Package roundd reads and writes rounds and the per-player game state.
package roundd

import (
	"time"

	"slotdemo/game/internal/dao/daoutil"
	"slotdemo/game/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewRoundDao)

// RoundFilter selects rounds; zero fields match everything.
type RoundFilter struct {
	UserID   uint64
	GameCode string
	From     *time.Time
	To       *time.Time
	MinWin   int64
	Offset   int
	Limit    int
}

// Summary aggregates rounds over a time range.
type Summary struct {
	Rounds     int64 `json:"rounds"`
	Players    int64 `json:"players"`
	TotalBet   int64 `json:"total_bet"`
	TotalWin   int64 `json:"total_win"`
	FreeSpins  int64 `json:"free_spins"`
	BiggestWin int64 `json:"biggest_win"`
}

type RoundDao interface {
	Create(tx *gorm.DB, r *entity.Round) error
	FindByReqID(db *gorm.DB, reqID string) (*entity.Round, error)
	FindByID(db *gorm.DB, id uint64) (*entity.Round, error)
	List(db *gorm.DB, f RoundFilter) ([]*entity.Round, int64, error)
	Summary(db *gorm.DB, from, to time.Time) (*Summary, error)

	// StateForUpdate locks the player's state row, creating it if missing.
	StateForUpdate(tx *gorm.DB, userID uint64, gameCode string) (*entity.PlayerGameState, error)
	FindState(db *gorm.DB, userID uint64, gameCode string) (*entity.PlayerGameState, error)
	SaveState(tx *gorm.DB, s *entity.PlayerGameState) error
}

type roundDao struct{}

func NewRoundDao() RoundDao { return &roundDao{} }

func (*roundDao) Create(tx *gorm.DB, r *entity.Round) error {
	return errors.WithStack(tx.Create(r).Error)
}

func (*roundDao) FindByReqID(db *gorm.DB, reqID string) (*entity.Round, error) {
	return daoutil.Take[entity.Round](db.Where("req_id = ?", reqID))
}

func (*roundDao) FindByID(db *gorm.DB, id uint64) (*entity.Round, error) {
	return daoutil.Take[entity.Round](db.Where("id = ?", id))
}

func (*roundDao) filter(db *gorm.DB, f RoundFilter) *gorm.DB {
	q := db.Model(&entity.Round{})
	if f.UserID != 0 {
		q = q.Where("user_id = ?", f.UserID)
	}
	if f.GameCode != "" {
		q = q.Where("game_code = ?", f.GameCode)
	}
	if f.From != nil {
		q = q.Where("created_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("created_at < ?", *f.To)
	}
	if f.MinWin > 0 {
		q = q.Where("win >= ?", f.MinWin)
	}
	return q
}

// List omits the result JSON; use FindByID for details.
func (d *roundDao) List(db *gorm.DB, f RoundFilter) ([]*entity.Round, int64, error) {
	q := d.filter(db, f)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, errors.WithStack(err)
	}
	var list []*entity.Round
	err := q.Omit("result").Order("id DESC").Offset(f.Offset).Limit(f.Limit).Find(&list).Error
	return list, total, errors.WithStack(err)
}

func (d *roundDao) Summary(db *gorm.DB, from, to time.Time) (*Summary, error) {
	var s Summary
	err := d.filter(db, RoundFilter{From: &from, To: &to}).Select(
		"COUNT(*) AS rounds, COUNT(DISTINCT user_id) AS players, COALESCE(SUM(bet),0) AS total_bet, " +
			"COALESCE(SUM(win),0) AS total_win, COALESCE(SUM(is_free_spin),0) AS free_spins, COALESCE(MAX(win),0) AS biggest_win",
	).Scan(&s).Error
	return &s, errors.WithStack(err)
}

func (*roundDao) StateForUpdate(tx *gorm.DB, userID uint64, gameCode string) (*entity.PlayerGameState, error) {
	err := tx.Clauses(clause.OnConflict{DoNothing: true}).
		Create(&entity.PlayerGameState{UserID: userID, GameCode: gameCode, UpdatedAt: time.Now()}).Error
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return daoutil.Take[entity.PlayerGameState](tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND game_code = ?", userID, gameCode))
}

func (*roundDao) FindState(db *gorm.DB, userID uint64, gameCode string) (*entity.PlayerGameState, error) {
	return daoutil.Take[entity.PlayerGameState](db.Where("user_id = ? AND game_code = ?", userID, gameCode))
}

func (*roundDao) SaveState(tx *gorm.DB, s *entity.PlayerGameState) error {
	s.UpdatedAt = time.Now()
	return errors.WithStack(tx.Save(s).Error)
}
