// Package v202612230000 adds the language of a player's account, which
// their mails are written in (frozen snapshot).
package v202612230000

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

type User struct {
	Lang string `gorm:"size:8;not null;default:en"` // en / zh-TW
}

func (*User) TableName() string { return "users" }

var GormMigration = &gormigrate.Migration{
	ID: "202612230000",
	Migrate: func(tx *gorm.DB) error {
		return tx.Migrator().AddColumn(&User{}, "Lang")
	},
	Rollback: func(tx *gorm.DB) error {
		return tx.Migrator().DropColumn(&User{}, "Lang")
	},
}
