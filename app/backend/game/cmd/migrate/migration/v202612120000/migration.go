package v202612120000

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

var GormMigration = &gormigrate.Migration{
	ID: "202612120000",
	Migrate: func(tx *gorm.DB) error {
		m := tx.Migrator()
		for _, col := range []string{"RoundRef", "Status", "UpdatedAt"} {
			if err := m.AddColumn(&Round{}, col); err != nil {
				return err
			}
		}
		// Rounds played before were settled in game's own wallet; give each
		// a unique reference before the unique index is created.
		if err := tx.Exec(`UPDATE rounds SET round_ref = CONCAT('legacy-', id), updated_at = created_at`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`CREATE UNIQUE INDEX uk_rounds_ref ON rounds (round_ref)`).Error; err != nil {
			return err
		}
		if err := m.CreateIndex(&Round{}, "idx_rounds_status_updated"); err != nil {
			return err
		}
		return m.DropTable("wallet_ledger", "wallets")
	},
	Rollback: func(tx *gorm.DB) error {
		m := tx.Migrator()
		if err := tx.Exec(`DROP INDEX uk_rounds_ref ON rounds`).Error; err != nil {
			return err
		}
		if err := m.DropIndex(&Round{}, "idx_rounds_status_updated"); err != nil {
			return err
		}
		for _, col := range []string{"RoundRef", "Status", "UpdatedAt"} {
			if err := m.DropColumn(&Round{}, col); err != nil {
				return err
			}
		}
		return tx.AutoMigrate(&Wallet{}, &WalletLedger{})
	},
}
