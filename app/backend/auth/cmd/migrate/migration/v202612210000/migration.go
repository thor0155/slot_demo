// Package v202612210000 adds support TOTP resets by idempotency key: the
// key is written in the reset's transaction, so a retry finds the reset
// that committed and never runs it again (frozen snapshot).
package v202612210000

import (
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

type TotpReset struct {
	IdempotencyKey string    `gorm:"type:varchar(64);primaryKey"`
	UserID         uint64    `gorm:"not null;index:idx_totp_resets_user"`
	CreatedAt      time.Time `gorm:"not null"`
}

func (*TotpReset) TableName() string { return "totp_resets" }

var GormMigration = &gormigrate.Migration{
	ID: "202612210000",
	Migrate: func(tx *gorm.DB) error {
		return tx.AutoMigrate(&TotpReset{})
	},
	Rollback: func(tx *gorm.DB) error {
		return tx.Migrator().DropTable(&TotpReset{})
	},
}
