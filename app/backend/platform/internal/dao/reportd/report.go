// Package reportd reads the ledger and rounds for the gaming reports, and
// reads and writes the report tables (docs/12-accounting.md).
package reportd

import (
	"database/sql"
	"time"

	"slotdemo/platform/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewReportDao)

// Period formats of DATE_FORMAT: a report period's key.
const (
	PeriodDay   = "%Y-%m-%d"
	PeriodMonth = "%Y-%m"
	PeriodYear  = "%Y"
)

// PeriodPlay is the play of a period (or a game, or a player).
type PeriodPlay struct {
	Key       string
	Bets      int64 // before rollbacks
	Wins      int64
	Rollbacks int64
	Rounds    int64
	Players   int64
}

// PeriodWallet is one ledger entry type in a period.
type PeriodWallet struct {
	Key    string
	Type   string
	Amount int64
}

// PeriodDays is what report_days says of a period.
type PeriodDays struct {
	Key        string
	Closed     int64 // closed days
	NewWallets int64
}

// GamePlay is one game's play, with its provider when it is in the catalog.
type GamePlay struct {
	PeriodPlay
	Provider string
}

type ReportDao interface {
	// LockDay returns the day's row locked for update, creating it open.
	LockDay(tx *gorm.DB, day time.Time) (*entity.ReportDay, error)
	// Rebuild reads the day's play and ledger types between start and end.
	PlayerRows(tx *gorm.DB, day, start, end time.Time) ([]*entity.ReportPlayerDaily, error)
	WalletRows(tx *gorm.DB, day, start, end time.Time) ([]*entity.ReportWalletDaily, error)
	NewWallets(tx *gorm.DB, start, end time.Time) (int64, error)
	// Replace puts the day's rows in place of the ones it had, and saves d.
	Replace(tx *gorm.DB, d *entity.ReportDay, players []*entity.ReportPlayerDaily, wallets []*entity.ReportWalletDaily) error

	// The days the worker must look at.
	OpenDaysBefore(db *gorm.DB, day time.Time) ([]time.Time, error)
	LastDay(db *gorm.DB) (*time.Time, error)
	FirstEntryAt(db *gorm.DB) (*time.Time, error)

	// Reads of the report tables, from and to included.
	Play(db *gorm.DB, from, to time.Time, period string) ([]PeriodPlay, error)
	Wallet(db *gorm.DB, from, to time.Time, period string) ([]PeriodWallet, error)
	Days(db *gorm.DB, from, to time.Time, period string) ([]PeriodDays, error)
	Games(db *gorm.DB, from, to time.Time) ([]GamePlay, error)
	// Players ranks players by orderBy (an expression of bets, wins, rollbacks).
	Players(db *gorm.DB, from, to time.Time, orderBy string, limit int) ([]PeriodPlay, error)
	Deposits(db *gorm.DB, start, end time.Time, afterID uint64, limit int) ([]*entity.LedgerEntry, error)
}

type reportDao struct{}

func NewReportDao() ReportDao { return &reportDao{} }

func (*reportDao) LockDay(tx *gorm.DB, day time.Time) (*entity.ReportDay, error) {
	d := &entity.ReportDay{Day: day, Status: entity.ReportOpen, RebuiltAt: time.Now()}
	if err := tx.Clauses(clause.Insert{Modifier: "IGNORE"}).Create(d).Error; err != nil {
		return nil, errors.WithStack(err)
	}
	var got entity.ReportDay
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("day = ?", day).Take(&got).Error
	return &got, errors.WithStack(err)
}

func (*reportDao) PlayerRows(tx *gorm.DB, day, start, end time.Time) ([]*entity.ReportPlayerDaily, error) {
	type key struct {
		user uint64
		game string
	}
	rows := map[key]*entity.ReportPlayerDaily{}
	var order []key
	row := func(k key) *entity.ReportPlayerDaily {
		r, ok := rows[k]
		if !ok {
			r = &entity.ReportPlayerDaily{Day: day, UserID: k.user, GameCode: k.game}
			rows[k] = r
			order = append(order, k)
		}
		return r
	}
	var money []struct {
		UserID    uint64
		GameCode  string
		Bets      int64
		Wins      int64
		Rollbacks int64
	}
	err := tx.Raw(`SELECT user_id, game_code,
			COALESCE(SUM(CASE WHEN type = ? THEN -amount END), 0) AS bets,
			COALESCE(SUM(CASE WHEN type = ? THEN amount END), 0) AS wins,
			COALESCE(SUM(CASE WHEN type = ? THEN amount END), 0) AS rollbacks
		FROM wallet_ledger WHERE ref_type = ? AND created_at >= ? AND created_at < ?
		GROUP BY user_id, game_code ORDER BY user_id, game_code`,
		entity.LedgerBet, entity.LedgerPayout, entity.LedgerBetRollback, entity.RefRound, start, end).Scan(&money).Error
	if err != nil {
		return nil, errors.WithStack(err)
	}
	for _, m := range money {
		r := row(key{m.UserID, m.GameCode})
		r.Bets, r.Wins, r.Rollbacks = m.Bets, m.Wins, m.Rollbacks
	}
	var started []struct {
		UserID   uint64
		GameCode string
		Rounds   int64
	}
	err = tx.Raw(`SELECT user_id, game_code, COUNT(*) AS rounds FROM rounds
		WHERE created_at >= ? AND created_at < ? GROUP BY user_id, game_code ORDER BY user_id, game_code`,
		start, end).Scan(&started).Error
	if err != nil {
		return nil, errors.WithStack(err)
	}
	for _, s := range started {
		row(key{s.UserID, s.GameCode}).Rounds = s.Rounds
	}
	out := make([]*entity.ReportPlayerDaily, len(order))
	for i, k := range order {
		out[i] = rows[k]
	}
	return out, nil
}

func (*reportDao) WalletRows(tx *gorm.DB, day, start, end time.Time) ([]*entity.ReportWalletDaily, error) {
	var out []*entity.ReportWalletDaily
	err := tx.Raw(`SELECT type, COUNT(*) AS entries, SUM(amount) AS amount FROM wallet_ledger
		WHERE created_at >= ? AND created_at < ? GROUP BY type ORDER BY type`, start, end).Scan(&out).Error
	for _, r := range out {
		r.Day = day
	}
	return out, errors.WithStack(err)
}

func (*reportDao) NewWallets(tx *gorm.DB, start, end time.Time) (int64, error) {
	var n int64
	err := tx.Model(&entity.Wallet{}).Where("created_at >= ? AND created_at < ?", start, end).Count(&n).Error
	return n, errors.WithStack(err)
}

func (*reportDao) Replace(tx *gorm.DB, d *entity.ReportDay, players []*entity.ReportPlayerDaily, wallets []*entity.ReportWalletDaily) error {
	if err := tx.Where("day = ?", d.Day).Delete(&entity.ReportPlayerDaily{}).Error; err != nil {
		return errors.WithStack(err)
	}
	if err := tx.Where("day = ?", d.Day).Delete(&entity.ReportWalletDaily{}).Error; err != nil {
		return errors.WithStack(err)
	}
	if len(players) > 0 {
		if err := tx.CreateInBatches(players, 500).Error; err != nil {
			return errors.WithStack(err)
		}
	}
	if len(wallets) > 0 {
		if err := tx.Create(wallets).Error; err != nil {
			return errors.WithStack(err)
		}
	}
	return errors.WithStack(tx.Save(d).Error)
}

func (*reportDao) OpenDaysBefore(db *gorm.DB, day time.Time) ([]time.Time, error) {
	var days []time.Time
	err := db.Model(&entity.ReportDay{}).Where("status = ? AND day < ?", entity.ReportOpen, day).
		Order("day").Pluck("day", &days).Error
	return days, errors.WithStack(err)
}

func (*reportDao) LastDay(db *gorm.DB) (*time.Time, error) {
	return nullTime(db.Raw("SELECT MAX(day) FROM report_days"))
}

func (*reportDao) FirstEntryAt(db *gorm.DB) (*time.Time, error) {
	return nullTime(db.Raw("SELECT MIN(created_at) FROM wallet_ledger"))
}

func (*reportDao) Play(db *gorm.DB, from, to time.Time, period string) ([]PeriodPlay, error) {
	var out []PeriodPlay
	err := db.Raw(`SELECT DATE_FORMAT(day, ?) AS `+"`key`"+`, SUM(bets) AS bets, SUM(wins) AS wins,
			SUM(rollbacks) AS rollbacks, SUM(rounds) AS rounds,
			COUNT(DISTINCT CASE WHEN rounds > 0 THEN user_id END) AS players
		FROM report_player_daily WHERE day BETWEEN ? AND ? GROUP BY 1 ORDER BY 1`, period, from, to).Scan(&out).Error
	return out, errors.WithStack(err)
}

func (*reportDao) Wallet(db *gorm.DB, from, to time.Time, period string) ([]PeriodWallet, error) {
	var out []PeriodWallet
	err := db.Raw(`SELECT DATE_FORMAT(day, ?) AS `+"`key`"+`, type, SUM(amount) AS amount
		FROM report_wallet_daily WHERE day BETWEEN ? AND ? GROUP BY 1, type ORDER BY 1, type`, period, from, to).Scan(&out).Error
	return out, errors.WithStack(err)
}

func (*reportDao) Days(db *gorm.DB, from, to time.Time, period string) ([]PeriodDays, error) {
	var out []PeriodDays
	err := db.Raw(`SELECT DATE_FORMAT(day, ?) AS `+"`key`"+`, SUM(status = ?) AS closed, SUM(new_wallets) AS new_wallets
		FROM report_days WHERE day BETWEEN ? AND ? GROUP BY 1 ORDER BY 1`, period, entity.ReportClosed, from, to).Scan(&out).Error
	return out, errors.WithStack(err)
}

func (*reportDao) Games(db *gorm.DB, from, to time.Time) ([]GamePlay, error) {
	var out []GamePlay
	err := db.Raw(`SELECT r.game_code AS `+"`key`"+`, COALESCE(MAX(g.provider_code), '') AS provider,
			SUM(r.bets) AS bets, SUM(r.wins) AS wins, SUM(r.rollbacks) AS rollbacks, SUM(r.rounds) AS rounds,
			COUNT(DISTINCT CASE WHEN r.rounds > 0 THEN r.user_id END) AS players
		FROM report_player_daily r LEFT JOIN games g ON g.code = r.game_code
		WHERE r.day BETWEEN ? AND ? GROUP BY r.game_code ORDER BY SUM(r.bets) - SUM(r.rollbacks) DESC, r.game_code`,
		from, to).Scan(&out).Error
	return out, errors.WithStack(err)
}

func (*reportDao) Players(db *gorm.DB, from, to time.Time, orderBy string, limit int) ([]PeriodPlay, error) {
	var out []PeriodPlay
	err := db.Raw(`SELECT CAST(user_id AS CHAR) AS `+"`key`"+`, SUM(bets) AS bets, SUM(wins) AS wins,
			SUM(rollbacks) AS rollbacks, SUM(rounds) AS rounds
		FROM report_player_daily WHERE day BETWEEN ? AND ? GROUP BY user_id
		ORDER BY `+orderBy+` DESC, user_id LIMIT ?`, from, to, limit).Scan(&out).Error
	return out, errors.WithStack(err)
}

// Deposits is up to limit deposit entries of [start, end) after the entry
// afterID, by ID.
func (*reportDao) Deposits(db *gorm.DB, start, end time.Time, afterID uint64, limit int) ([]*entity.LedgerEntry, error) {
	var out []*entity.LedgerEntry
	err := db.Where("type = ? AND created_at >= ? AND created_at < ? AND id > ?", entity.LedgerDeposit, start, end, afterID).
		Order("id").Limit(limit).Find(&out).Error
	return out, errors.WithStack(err)
}

// nullTime reads a single time that may be NULL (nil then).
func nullTime(q *gorm.DB) (*time.Time, error) {
	var t sql.NullTime
	if err := q.Row().Scan(&t); err != nil {
		return nil, errors.WithStack(err)
	}
	if !t.Valid {
		return nil, nil
	}
	return &t.Time, nil
}
