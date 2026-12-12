package v202612170000

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// GormMigration adds providers.callback_url and provider_callbacks.
var GormMigration = &gormigrate.Migration{
	ID: "202612170000",
	Migrate: func(tx *gorm.DB) error {
		if err := tx.Migrator().AddColumn(&Provider{}, "CallbackURL"); err != nil {
			return err
		}
		return tx.AutoMigrate(&ProviderCallback{})
	},
	Rollback: func(tx *gorm.DB) error {
		if err := tx.Migrator().DropTable(&ProviderCallback{}); err != nil {
			return err
		}
		return tx.Migrator().DropColumn(&Provider{}, "CallbackURL")
	},
}
