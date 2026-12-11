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
		// The wallet moved to platform without its balances. The tables are
		// kept under other names, not dropped: they hold paid deposits that
		// reconciliation or a move back may need. Drop them once settled.
		return tx.Exec(`RENAME TABLE wallets TO ` + legacyWallets + `, wallet_ledger TO ` + legacyLedger).Error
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
		if m.HasTable(legacyWallets) && m.HasTable(legacyLedger) {
			return tx.Exec(`RENAME TABLE ` + legacyWallets + ` TO wallets, ` + legacyLedger + ` TO wallet_ledger`).Error
		}
		// a database migrated by an earlier build of this migration, which
		// dropped the tables: recreate them empty
		return tx.AutoMigrate(&Wallet{}, &WalletLedger{})
	},
}

// The names game's wallet tables are archived under.
const (
	legacyWallets = "wallets_legacy_202612"
	legacyLedger  = "wallet_ledger_legacy_202612"
)
