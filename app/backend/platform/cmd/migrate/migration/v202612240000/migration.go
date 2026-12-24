// Package v202612240000 adds a game's info for players, which its provider
// gives (docs/13-provider-integration.md#game-info): RTP, volatility,
// maximum win and a short description by language (frozen snapshot).
package v202612240000

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

type Game struct {
	RTPBP       int    `gorm:"column:rtp_bp;not null;default:0"`
	Volatility  string `gorm:"size:16;not null;default:''"`
	MaxWinX     int    `gorm:"not null;default:0"`
	Description string `gorm:"type:text"`
}

func (*Game) TableName() string { return "games" }

var columns = []string{"RTPBP", "Volatility", "MaxWinX", "Description"}

var GormMigration = &gormigrate.Migration{
	ID: "202612240000",
	Migrate: func(tx *gorm.DB) error {
		for _, c := range columns {
			if err := tx.Migrator().AddColumn(&Game{}, c); err != nil {
				return err
			}
		}
		return nil
	},
	Rollback: func(tx *gorm.DB) error {
		for _, c := range columns {
			if err := tx.Migrator().DropColumn(&Game{}, c); err != nil {
				return err
			}
		}
		return nil
	},
}
