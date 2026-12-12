package v202612140000

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// devLaunchURL is the game client of the local docker-compose stack. Other
// environments set their own through the internal games API.
const devLaunchURL = "http://localhost:5173"

// GormMigration adds games.launch_url and points the seeded game at the
// local game client.
var GormMigration = &gormigrate.Migration{
	ID: "202612140000",
	Migrate: func(tx *gorm.DB) error {
		if err := tx.Migrator().AddColumn(&Game{}, "LaunchURL"); err != nil {
			return err
		}
		return tx.Model(&Game{}).Where("code = ?", "cosmic-cascade").Update("launch_url", devLaunchURL).Error
	},
	Rollback: func(tx *gorm.DB) error {
		return tx.Migrator().DropColumn(&Game{}, "LaunchURL")
	},
}
