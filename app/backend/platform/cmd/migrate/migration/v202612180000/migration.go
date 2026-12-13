// Package v202612180000 adds test players (phase 4.6.4c): the only players
// an admin may issue a test launch for (frozen snapshot).
package v202612180000

import (
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

type TestPlayer struct {
	UserID    uint64    `gorm:"primaryKey;autoIncrement:false"`
	Operator  string    `gorm:"size:64;not null"`
	Note      string    `gorm:"size:255;not null;default:''"`
	CreatedAt time.Time `gorm:"not null"`
}

func (*TestPlayer) TableName() string { return "test_players" }

var GormMigration = &gormigrate.Migration{
	ID: "202612180000",
	Migrate: func(tx *gorm.DB) error {
		return tx.AutoMigrate(&TestPlayer{})
	},
	Rollback: func(tx *gorm.DB) error {
		return tx.Migrator().DropTable(&TestPlayer{})
	},
}
