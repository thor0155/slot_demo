// Package v202612210000 adds the gaming reports (phase 5.3,
// docs/12-accounting.md): the game of each ledger entry, an index for the
// rounds of a day, and the report tables (frozen snapshot).
package v202612210000

import (
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

type WalletLedger struct {
	// GameCode is the game of a round's entry; empty for the others.
	GameCode string `gorm:"size:32;not null;default:''"`
}

func (*WalletLedger) TableName() string { return "wallet_ledger" }

type Round struct {
	CreatedAt time.Time `gorm:"not null;index:idx_rounds_created"`
}

func (*Round) TableName() string { return "rounds" }

// ReportDay is one report day: open while its figures may still change,
// closed after that. The totals are for a quick look.
type ReportDay struct {
	Day        time.Time `gorm:"type:date;primaryKey"`
	Status     string    `gorm:"size:8;not null"` // open / closed
	Bets       int64     `gorm:"not null"`        // net of rollbacks
	Wins       int64     `gorm:"not null"`
	Rounds     int64     `gorm:"not null"`
	Players    int64     `gorm:"not null"`
	NewWallets int64     `gorm:"not null"`
	RebuiltAt  time.Time `gorm:"not null"`
}

func (*ReportDay) TableName() string { return "report_days" }

// ReportPlayerDaily is one player's play of one game on one day: bets,
// wins and rollbacks by ledger time, rounds by when they started.
type ReportPlayerDaily struct {
	Day       time.Time `gorm:"type:date;primaryKey"`
	UserID    uint64    `gorm:"primaryKey;autoIncrement:false;index"`
	GameCode  string    `gorm:"size:32;primaryKey"`
	Bets      int64     `gorm:"not null"`
	Wins      int64     `gorm:"not null"`
	Rollbacks int64     `gorm:"not null"`
	Rounds    int64     `gorm:"not null"`
}

func (*ReportPlayerDaily) TableName() string { return "report_player_daily" }

// ReportWalletDaily is one ledger entry type on one day.
type ReportWalletDaily struct {
	Day     time.Time `gorm:"type:date;primaryKey"`
	Type    string    `gorm:"size:16;primaryKey"`
	Entries int64     `gorm:"not null"`
	Amount  int64     `gorm:"not null"`
}

func (*ReportWalletDaily) TableName() string { return "report_wallet_daily" }

var GormMigration = &gormigrate.Migration{
	ID: "202612210000",
	Migrate: func(tx *gorm.DB) error {
		if err := tx.Migrator().AddColumn(&WalletLedger{}, "GameCode"); err != nil {
			return err
		}
		// a round's entries name it "{game_code}:{round_id}"
		if err := tx.Exec("UPDATE wallet_ledger SET game_code = SUBSTRING_INDEX(ref_id, ':', 1) WHERE ref_type = 'round'").Error; err != nil {
			return err
		}
		if err := tx.Migrator().CreateIndex(&Round{}, "idx_rounds_created"); err != nil {
			return err
		}
		return tx.AutoMigrate(&ReportDay{}, &ReportPlayerDaily{}, &ReportWalletDaily{})
	},
	Rollback: func(tx *gorm.DB) error {
		if err := tx.Migrator().DropTable(&ReportDay{}, &ReportPlayerDaily{}, &ReportWalletDaily{}); err != nil {
			return err
		}
		if err := tx.Migrator().DropIndex(&Round{}, "idx_rounds_created"); err != nil {
			return err
		}
		return tx.Migrator().DropColumn(&WalletLedger{}, "GameCode")
	},
}
