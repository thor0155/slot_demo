// Package v202612200000 adds an idempotency key to announcements: admin
// sends one per announcement it creates, so a retried create adds it once
// (frozen snapshot).
package v202612200000

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

type Announcement struct {
	// IdempotencyKey is the creator's key; NULL for announcements made without one.
	IdempotencyKey *string `gorm:"size:64;uniqueIndex:uk_announcements_idempotency_key"`
}

func (*Announcement) TableName() string { return "announcements" }

var GormMigration = &gormigrate.Migration{
	ID: "202612200000",
	Migrate: func(tx *gorm.DB) error {
		if err := tx.Migrator().AddColumn(&Announcement{}, "IdempotencyKey"); err != nil {
			return err
		}
		return tx.Migrator().CreateIndex(&Announcement{}, "uk_announcements_idempotency_key")
	},
	Rollback: func(tx *gorm.DB) error {
		if err := tx.Migrator().DropIndex(&Announcement{}, "uk_announcements_idempotency_key"); err != nil {
			return err
		}
		return tx.Migrator().DropColumn(&Announcement{}, "IdempotencyKey")
	},
}
