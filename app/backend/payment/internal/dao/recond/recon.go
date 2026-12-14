// Package recond reads and writes reconciliation runs and their issues, and
// reads the orders a run compares (docs/12-accounting.md#reconciliation).
package recond

import (
	"time"

	"slotdemo/payment/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/go-sql-driver/mysql"
	"github.com/google/wire"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewReconDao)

// ErrRunning is a run started while one for the same day and kind runs.
var ErrRunning = errors.New("a run for this day and kind is running")

// RunFilter narrows the run list; zero values match everything.
type RunFilter struct {
	From, To *time.Time // days, included
	Kind     string
	Offset   int
	Limit    int
}

type ReconDao interface {
	// CreateRun inserts a running run; ErrRunning if one for its day and
	// kind is running.
	CreateRun(db *gorm.DB, r *entity.ReconRun) error
	// FinishRun records a run's outcome and lets the day and kind run again.
	FinishRun(db *gorm.DB, r *entity.ReconRun) error
	// FailStale marks failed the runs still running since before cutoff
	// (their process stopped), so their day and kind can run again.
	FailStale(db *gorm.DB, cutoff time.Time) (int64, error)
	FindRun(db *gorm.DB, id uint64) (*entity.ReconRun, error)
	ListRuns(db *gorm.DB, f RunFilter) ([]*entity.ReconRun, int64, error)
	// LastScheduledDone is the latest day a scheduled run of kind finished.
	LastScheduledDone(db *gorm.DB, kind string) (*time.Time, error)
	// LastScheduledFailure is when the latest scheduled run of the day and
	// kind failed, nil if none did.
	LastScheduledFailure(db *gorm.DB, day time.Time, kind string) (*time.Time, error)

	// Items is the issues of a day and kind; locked for the transaction tx
	// when lock.
	Items(tx *gorm.DB, day time.Time, kind string, lock bool) ([]*entity.ReconItem, error)
	ListItems(db *gorm.DB, day time.Time, kind, status string) ([]*entity.ReconItem, error)
	SaveItem(tx *gorm.DB, it *entity.ReconItem) error
	FindItemForUpdate(tx *gorm.DB, id uint64) (*entity.ReconItem, error)

	// OrdersPaidIn is the orders paid in [start, end) with a trade number.
	OrdersPaidIn(db *gorm.DB, start, end time.Time) ([]*entity.PaymentOrder, error)
	// OrdersCreditedIn is the orders credited in [start, end).
	OrdersCreditedIn(db *gorm.DB, start, end time.Time) ([]*entity.PaymentOrder, error)
	// OrdersStuckPaid is the orders paid in [start, end) and before
	// cutoff that are still paid, not credited.
	OrdersStuckPaid(db *gorm.DB, start, end, cutoff time.Time) ([]*entity.PaymentOrder, error)
	OrdersByID(db *gorm.DB, ids []uint64) ([]*entity.PaymentOrder, error)
}

type reconDao struct{}

func NewReconDao() ReconDao { return &reconDao{} }

func (*reconDao) CreateRun(db *gorm.DB, r *entity.ReconRun) error {
	err := db.Create(r).Error
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1062 {
		return ErrRunning
	}
	return errors.WithStack(err)
}

func (*reconDao) FinishRun(db *gorm.DB, r *entity.ReconRun) error {
	return errors.WithStack(db.Model(&entity.ReconRun{}).Where("id = ?", r.ID).Updates(map[string]any{
		"status": r.Status, "matched": r.Matched, "issues": r.Issues, "cleared": r.Cleared, "error": r.Error,
		"finished_at": r.FinishedAt, "running_key": nil}).Error)
}

func (*reconDao) FailStale(db *gorm.DB, cutoff time.Time) (int64, error) {
	res := db.Model(&entity.ReconRun{}).Where("status = ? AND started_at < ?", entity.RunRunning, cutoff).
		Updates(map[string]any{"status": entity.RunFailed, "error": "stopped before it finished",
			"finished_at": time.Now(), "running_key": nil})
	return res.RowsAffected, errors.WithStack(res.Error)
}

func (*reconDao) FindRun(db *gorm.DB, id uint64) (*entity.ReconRun, error) {
	var r entity.ReconRun
	err := db.Where("id = ?", id).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &r, errors.WithStack(err)
}

func (*reconDao) ListRuns(db *gorm.DB, f RunFilter) ([]*entity.ReconRun, int64, error) {
	q := db.Model(&entity.ReconRun{})
	if f.From != nil {
		q = q.Where("day >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("day <= ?", *f.To)
	}
	if f.Kind != "" {
		q = q.Where("kind = ?", f.Kind)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, errors.WithStack(err)
	}
	var list []*entity.ReconRun
	err := q.Order("id DESC").Offset(f.Offset).Limit(f.Limit).Find(&list).Error
	return list, total, errors.WithStack(err)
}

func (*reconDao) LastScheduledDone(db *gorm.DB, kind string) (*time.Time, error) {
	var list []*entity.ReconRun
	err := db.Where("kind = ? AND started_by = ? AND status = ?", kind, ScheduleStarter, entity.RunDone).
		Order("day DESC").Limit(1).Find(&list).Error
	if err != nil || len(list) == 0 {
		return nil, errors.WithStack(err)
	}
	return &list[0].Day, nil
}

func (*reconDao) LastScheduledFailure(db *gorm.DB, day time.Time, kind string) (*time.Time, error) {
	var list []*entity.ReconRun
	err := db.Where("day = ? AND kind = ? AND started_by = ? AND status = ?", day, kind, ScheduleStarter, entity.RunFailed).
		Order("id DESC").Limit(1).Find(&list).Error
	if err != nil || len(list) == 0 {
		return nil, errors.WithStack(err)
	}
	return list[0].FinishedAt, nil
}

// ScheduleStarter is the started_by of the scheduled runs.
const ScheduleStarter = "schedule"

func (*reconDao) Items(tx *gorm.DB, day time.Time, kind string, lock bool) ([]*entity.ReconItem, error) {
	q := tx.Where("day = ? AND kind = ?", day, kind)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var list []*entity.ReconItem
	err := q.Order("id").Find(&list).Error
	return list, errors.WithStack(err)
}

func (*reconDao) ListItems(db *gorm.DB, day time.Time, kind, status string) ([]*entity.ReconItem, error) {
	q := db.Where("day = ? AND kind = ?", day, kind)
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var list []*entity.ReconItem
	err := q.Order("id").Find(&list).Error
	return list, errors.WithStack(err)
}

func (*reconDao) SaveItem(tx *gorm.DB, it *entity.ReconItem) error {
	return errors.WithStack(tx.Save(it).Error)
}

func (*reconDao) FindItemForUpdate(tx *gorm.DB, id uint64) (*entity.ReconItem, error) {
	var it entity.ReconItem
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&it).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &it, errors.WithStack(err)
}

func (*reconDao) OrdersPaidIn(db *gorm.DB, start, end time.Time) ([]*entity.PaymentOrder, error) {
	var list []*entity.PaymentOrder
	err := db.Where("paid_at >= ? AND paid_at < ? AND provider_trade_no <> ''", start, end).Order("id").Find(&list).Error
	return list, errors.WithStack(err)
}

func (*reconDao) OrdersCreditedIn(db *gorm.DB, start, end time.Time) ([]*entity.PaymentOrder, error) {
	var list []*entity.PaymentOrder
	err := db.Where("credited_at >= ? AND credited_at < ?", start, end).Order("id").Find(&list).Error
	return list, errors.WithStack(err)
}

func (*reconDao) OrdersStuckPaid(db *gorm.DB, start, end, cutoff time.Time) ([]*entity.PaymentOrder, error) {
	var list []*entity.PaymentOrder
	err := db.Where("status = ? AND paid_at >= ? AND paid_at < ? AND paid_at < ?", entity.OrderPaid, start, end, cutoff).
		Order("id").Find(&list).Error
	return list, errors.WithStack(err)
}

func (*reconDao) OrdersByID(db *gorm.DB, ids []uint64) ([]*entity.PaymentOrder, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var list []*entity.PaymentOrder
	err := db.Where("id IN ?", ids).Find(&list).Error
	return list, errors.WithStack(err)
}
