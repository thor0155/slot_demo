// Package reportd reads the orders for the cash report, and reads and
// writes the report tables (docs/12-accounting.md).
package reportd

import (
	"database/sql"
	"time"

	"slotdemo/payment/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewReportDao)

// PeriodCash is the orders of a period (and of a pack, when asked by pack).
type PeriodCash struct {
	Key             string
	PackCode        string
	Created         int64
	Paid            int64
	PaidAmount      int64
	Credited        int64
	CreditedCredits int64
	Failed          int64
	Expired         int64
}

// PeriodDays is what report_days says of a period.
type PeriodDays struct {
	Key    string
	Closed int64 // closed days
}

type ReportDao interface {
	// LockDay locks the day's row (made open if missing) for the
	// transaction tx, so one rebuild of a day runs at a time.
	LockDay(tx *gorm.DB, day time.Time) (*entity.ReportDay, error)
	// Rows is the day's rows from the orders of [start, end): created,
	// failed and expired by creation, paid by payment, credited by credit.
	Rows(tx *gorm.DB, day, start, end time.Time) ([]*entity.ReportPaymentDaily, error)
	// Replace puts rows and d in place of the day's rows.
	Replace(tx *gorm.DB, d *entity.ReportDay, rows []*entity.ReportPaymentDaily) error
	OpenDaysBefore(db *gorm.DB, day time.Time) ([]time.Time, error)
	LastDay(db *gorm.DB) (*time.Time, error)
	FirstOrderAt(db *gorm.DB) (*time.Time, error)
	// Cash sums the rows of [from, to] by period (DATE_FORMAT), and by pack
	// when byPack.
	Cash(db *gorm.DB, from, to time.Time, period string, byPack bool) ([]PeriodCash, error)
	Days(db *gorm.DB, from, to time.Time, period string) ([]PeriodDays, error)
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

func (*reportDao) Rows(tx *gorm.DB, day, start, end time.Time) ([]*entity.ReportPaymentDaily, error) {
	var out []*entity.ReportPaymentDaily
	err := tx.Raw(`SELECT provider, pack_code, SUM(created) AS created, SUM(paid) AS paid,
			SUM(paid_amount) AS paid_amount, SUM(credited) AS credited, SUM(credited_credits) AS credited_credits,
			SUM(failed) AS failed, SUM(expired) AS expired
		FROM (
			SELECT provider, pack_code, COUNT(*) AS created, 0 AS paid, 0 AS paid_amount, 0 AS credited,
				0 AS credited_credits, SUM(status = ?) AS failed, SUM(status = ?) AS expired
			FROM payment_orders WHERE created_at >= ? AND created_at < ? GROUP BY provider, pack_code
			UNION ALL
			SELECT provider, pack_code, 0, COUNT(*), SUM(amount), 0, 0, 0, 0
			FROM payment_orders WHERE paid_at >= ? AND paid_at < ? GROUP BY provider, pack_code
			UNION ALL
			SELECT provider, pack_code, 0, 0, 0, COUNT(*), SUM(credits), 0, 0
			FROM payment_orders WHERE credited_at >= ? AND credited_at < ? GROUP BY provider, pack_code
		) t GROUP BY provider, pack_code ORDER BY provider, pack_code`,
		entity.OrderFailed, entity.OrderExpired, start, end, start, end, start, end).Scan(&out).Error
	for _, r := range out {
		r.Day = day
	}
	return out, errors.WithStack(err)
}

func (*reportDao) Replace(tx *gorm.DB, d *entity.ReportDay, rows []*entity.ReportPaymentDaily) error {
	if err := tx.Where("day = ?", d.Day).Delete(&entity.ReportPaymentDaily{}).Error; err != nil {
		return errors.WithStack(err)
	}
	if len(rows) > 0 {
		if err := tx.CreateInBatches(rows, 500).Error; err != nil {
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

func (*reportDao) FirstOrderAt(db *gorm.DB) (*time.Time, error) {
	return nullTime(db.Raw("SELECT MIN(created_at) FROM payment_orders"))
}

func (*reportDao) Cash(db *gorm.DB, from, to time.Time, period string, byPack bool) ([]PeriodCash, error) {
	pack, group := "'' AS pack_code", "1"
	if byPack {
		pack, group = "pack_code", "1, pack_code"
	}
	var out []PeriodCash
	err := db.Raw(`SELECT DATE_FORMAT(day, ?) AS `+"`key`"+`, `+pack+`, SUM(created) AS created, SUM(paid) AS paid,
			SUM(paid_amount) AS paid_amount, SUM(credited) AS credited, SUM(credited_credits) AS credited_credits,
			SUM(failed) AS failed, SUM(expired) AS expired
		FROM report_payment_daily WHERE day BETWEEN ? AND ? GROUP BY `+group+` ORDER BY `+group,
		period, from, to).Scan(&out).Error
	return out, errors.WithStack(err)
}

func (*reportDao) Days(db *gorm.DB, from, to time.Time, period string) ([]PeriodDays, error) {
	var out []PeriodDays
	err := db.Raw(`SELECT DATE_FORMAT(day, ?) AS `+"`key`"+`, SUM(status = ?) AS closed
		FROM report_days WHERE day BETWEEN ? AND ? GROUP BY 1 ORDER BY 1`, period, entity.ReportClosed, from, to).Scan(&out).Error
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
