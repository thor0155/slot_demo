package v202612160000

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// GormMigration adds providers and games.provider_code. The catalog starts
// empty: games without a provider are removed, and every game is added again
// by onboarding its provider (docs/13-provider-integration.md). Rounds and
// ledger entries of removed games stay.
//
// Every round so far is from our own game, provider slotdemo: its players
// are linked to it, so rounds still open when this runs can be credited or
// rolled back once slotdemo is onboarded.
var GormMigration = &gormigrate.Migration{
	ID: "202612160000",
	Migrate: func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&Provider{}, &ProviderPlayer{}); err != nil {
			return err
		}
		if err := tx.Migrator().AddColumn(&Game{}, "ProviderCode"); err != nil {
			return err
		}
		if err := tx.Migrator().CreateIndex(&Game{}, "ProviderCode"); err != nil {
			return err
		}
		if err := tx.Exec("INSERT IGNORE INTO provider_players (provider_code, user_id, created_at) " +
			"SELECT DISTINCT 'slotdemo', user_id, NOW() FROM rounds").Error; err != nil {
			return err
		}
		return tx.Where("provider_code = ''").Delete(&Game{}).Error
	},
	Rollback: func(tx *gorm.DB) error {
		if err := tx.Migrator().DropIndex(&Game{}, "ProviderCode"); err != nil {
			return err
		}
		if err := tx.Migrator().DropColumn(&Game{}, "ProviderCode"); err != nil {
			return err
		}
		return tx.Migrator().DropTable(&ProviderPlayer{}, &Provider{})
	},
}
