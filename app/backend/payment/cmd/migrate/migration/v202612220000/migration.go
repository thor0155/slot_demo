// Package v202612220000 adds the cash reports and reconciliation (phase
// 5.4, docs/12-accounting.md): indexes for an order's day of payment and
// credit and for the mock provider's trades of a day, and the report and
// reconciliation tables (frozen snapshot).
package v202612220000

import (
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// ReportDay is one report day: open while its figures may still change,
// closed after that. The totals are for a quick look.
type ReportDay struct {
	Day             time.Time `gorm:"type:date;primaryKey"`
	Status          string    `gorm:"size:8;not null"` // open / closed
	Created         int64     `gorm:"not null"`
	Paid            int64     `gorm:"not null"`
	PaidAmount      int64     `gorm:"not null"`
	Credited        int64     `gorm:"not null"`
	CreditedCredits int64     `gorm:"not null"`
	RebuiltAt       time.Time `gorm:"not null"`
}

func (*ReportDay) TableName() string { return "report_days" }

// ReportPaymentDaily is one provider's orders of one pack on one day:
// created, failed and expired by the day the order was created, paid by the
// day it was paid, credited by the day it was credited.
type ReportPaymentDaily struct {
	Day             time.Time `gorm:"type:date;primaryKey"`
	Provider        string    `gorm:"size:16;primaryKey"`
	PackCode        string    `gorm:"size:32;primaryKey"`
	Created         int64     `gorm:"not null"`
	Paid            int64     `gorm:"not null"`
	PaidAmount      int64     `gorm:"not null"`
	Credited        int64     `gorm:"not null"`
	CreditedCredits int64     `gorm:"not null"`
	Failed          int64     `gorm:"not null"`
	Expired         int64     `gorm:"not null"`
}

func (*ReportPaymentDaily) TableName() string { return "report_payment_daily" }

// ReconRun is one reconciliation of a day. RunningKey ("{day}:{kind}") is
// set only while the run is running: unique, so one day and kind never run
// twice at once.
type ReconRun struct {
	ID         uint64    `gorm:"primaryKey;autoIncrement"`
	Day        time.Time `gorm:"type:date;not null;index:idx_recon_runs_day_kind,priority:1"`
	Kind       string    `gorm:"size:16;not null;index:idx_recon_runs_day_kind,priority:2"` // provider / platform
	Status     string    `gorm:"size:16;not null"`                                          // running / done / failed
	Matched    int64     `gorm:"not null;default:0"`
	Issues     int64     `gorm:"not null;default:0"`
	Cleared    int64     `gorm:"not null;default:0"`
	StartedBy  string    `gorm:"size:64;not null"` // schedule, or admin:<id>
	RunningKey *string   `gorm:"size:32;uniqueIndex"`
	Error      string    `gorm:"size:255;not null;default:''"`
	StartedAt  time.Time `gorm:"not null"`
	FinishedAt *time.Time
}

func (*ReconRun) TableName() string { return "recon_runs" }

// ReconItem is one issue of a day and kind, kept across runs.
type ReconItem struct {
	ID         uint64    `gorm:"primaryKey;autoIncrement"`
	Day        time.Time `gorm:"type:date;not null;uniqueIndex:idx_recon_items_key,priority:1"`
	Kind       string    `gorm:"size:16;not null;uniqueIndex:idx_recon_items_key,priority:2"`
	Issue      string    `gorm:"size:32;not null;uniqueIndex:idx_recon_items_key,priority:3"`
	ItemKey    string    `gorm:"size:64;not null;uniqueIndex:idx_recon_items_key,priority:4"` // trade_no or order_id
	OrderID    uint64    `gorm:"not null;default:0"`
	TradeNo    string    `gorm:"size:64;not null;default:''"`
	Ours       string    `gorm:"type:json"`
	Theirs     string    `gorm:"type:json"`
	Status     string    `gorm:"size:16;not null;index"` // open / resolved / cleared
	FirstRunID uint64    `gorm:"not null"`
	LastRunID  uint64    `gorm:"not null;index"`
	ResolvedBy string    `gorm:"size:64;not null;default:''"`
	ResolvedAt *time.Time
	Note       string    `gorm:"size:255;not null;default:''"`
	CreatedAt  time.Time `gorm:"not null"`
	UpdatedAt  time.Time `gorm:"not null"`
}

func (*ReconItem) TableName() string { return "recon_items" }

var indexes = []struct{ name, table, cols string }{
	{"idx_payment_orders_paid", "payment_orders", "paid_at"},
	{"idx_payment_orders_credited", "payment_orders", "credited_at"},
	{"idx_payment_orders_trade", "payment_orders", "provider_trade_no"},
	{"idx_mock_trades_created", "mock_trades", "created_at"},
}

var GormMigration = &gormigrate.Migration{
	ID: "202612220000",
	Migrate: func(tx *gorm.DB) error {
		for _, ix := range indexes {
			if err := tx.Exec("CREATE INDEX " + ix.name + " ON " + ix.table + " (" + ix.cols + ")").Error; err != nil {
				return err
			}
		}
		return tx.AutoMigrate(&ReportDay{}, &ReportPaymentDaily{}, &ReconRun{}, &ReconItem{})
	},
	Rollback: func(tx *gorm.DB) error {
		if err := tx.Migrator().DropTable(&ReportDay{}, &ReportPaymentDaily{}, &ReconRun{}, &ReconItem{}); err != nil {
			return err
		}
		for _, ix := range indexes {
			if err := tx.Exec("DROP INDEX " + ix.name + " ON " + ix.table).Error; err != nil {
				return err
			}
		}
		return nil
	},
}
