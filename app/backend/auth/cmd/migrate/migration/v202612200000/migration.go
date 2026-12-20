// Package v202612200000 adds TOTP recovery codes: single-use codes a player
// signs in with, or turns TOTP off with, when the authenticator is lost.
// Only their SHA-256 is stored (frozen snapshot).
package v202612200000

import (
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

type TotpRecoveryCode struct {
	ID        uint64 `gorm:"primaryKey;autoIncrement"`
	UserID    uint64 `gorm:"not null;uniqueIndex:uk_recovery_user_hash,priority:1"`
	CodeHash  []byte `gorm:"type:binary(32);not null;uniqueIndex:uk_recovery_user_hash,priority:2"`
	UsedAt    *time.Time
	CreatedAt time.Time `gorm:"not null"`
}

func (*TotpRecoveryCode) TableName() string { return "totp_recovery_codes" }

var GormMigration = &gormigrate.Migration{
	ID: "202612200000",
	Migrate: func(tx *gorm.DB) error {
		return tx.AutoMigrate(&TotpRecoveryCode{})
	},
	Rollback: func(tx *gorm.DB) error {
		return tx.Migrator().DropTable(&TotpRecoveryCode{})
	},
}
