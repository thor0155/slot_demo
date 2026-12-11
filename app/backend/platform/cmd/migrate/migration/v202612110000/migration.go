package v202612110000

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

var GormMigration = &gormigrate.Migration{
	ID: "202612110000",
	Migrate: func(tx *gorm.DB) error {
		return tx.AutoMigrate(&Wallet{}, &WalletLedger{}, &Outbox{})
	},
	Rollback: func(tx *gorm.DB) error {
		return tx.Migrator().DropTable(&Outbox{}, &WalletLedger{}, &Wallet{})
	},
}
