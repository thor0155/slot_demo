package v202612130000

import (
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// GormMigration creates the catalog with the one game and the announcement
// game's lobby has shown so far.
var GormMigration = &gormigrate.Migration{
	ID: "202612130000",
	Migrate: func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&Game{}, &Announcement{}); err != nil {
			return err
		}
		now := time.Now()
		if err := tx.Create(&Game{Code: "cosmic-cascade", Name: "Cosmic Cascade", Status: "active", Sort: 10,
			CreatedAt: now, UpdatedAt: now}).Error; err != nil {
			return err
		}
		return tx.Create(&Announcement{Text: "Welcome to Slot Demo! All credits are virtual.", Sort: 10,
			Operator: "migration", CreatedAt: now, UpdatedAt: now}).Error
	},
	Rollback: func(tx *gorm.DB) error {
		return tx.Migrator().DropTable(&Announcement{}, &Game{})
	},
}
