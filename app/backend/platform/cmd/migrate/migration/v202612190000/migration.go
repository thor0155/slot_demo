// Package v202612190000 adds game icons: the image a provider uploads for
// each of its games, and on games the hash of the current one (frozen
// snapshot).
package v202612190000

import (
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

type Game struct {
	// IconHash is the hex SHA-256 of the game's icon; empty: no icon.
	IconHash string `gorm:"size:64;not null;default:''"`
}

func (*Game) TableName() string { return "games" }

type GameIcon struct {
	GameCode    string    `gorm:"primaryKey;size:32"`
	ContentType string    `gorm:"size:32;not null"`
	Data        []byte    `gorm:"type:mediumblob;not null"`
	Hash        string    `gorm:"size:64;not null"`
	UpdatedAt   time.Time `gorm:"not null"`
}

func (*GameIcon) TableName() string { return "game_icons" }

var GormMigration = &gormigrate.Migration{
	ID: "202612190000",
	Migrate: func(tx *gorm.DB) error {
		if err := tx.Migrator().AddColumn(&Game{}, "IconHash"); err != nil {
			return err
		}
		return tx.AutoMigrate(&GameIcon{})
	},
	Rollback: func(tx *gorm.DB) error {
		if err := tx.Migrator().DropTable(&GameIcon{}); err != nil {
			return err
		}
		return tx.Migrator().DropColumn(&Game{}, "IconHash")
	},
}
