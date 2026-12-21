// Package v202612220000 adds the players' own TOTP reset requests: a player
// with no authenticator and no recovery code asks to turn TOTP off, and it
// happens only after a wait (frozen snapshot).
package v202612220000

import (
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

type TotpResetRequest struct {
	ID        uint64    `gorm:"primaryKey;autoIncrement"`
	UserID    uint64    `gorm:"not null;index:idx_totp_reset_requests_user_status,priority:1"`
	Status    string    `gorm:"size:16;not null;index:idx_totp_reset_requests_user_status,priority:2"` // pending / cancelled / done
	DueAt     time.Time `gorm:"not null"`
	IP        string    `gorm:"size:45"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (*TotpResetRequest) TableName() string { return "totp_reset_requests" }

var GormMigration = &gormigrate.Migration{
	ID: "202612220000",
	Migrate: func(tx *gorm.DB) error {
		return tx.AutoMigrate(&TotpResetRequest{})
	},
	Rollback: func(tx *gorm.DB) error {
		return tx.Migrator().DropTable(&TotpResetRequest{})
	},
}
