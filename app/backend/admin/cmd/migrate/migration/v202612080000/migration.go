package v202612080000

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

var GormMigration = &gormigrate.Migration{
	ID: "202612080000",
	Migrate: func(tx *gorm.DB) error {
		return tx.AutoMigrate(&AdminUser{}, &AdminRefreshToken{}, &AuditLog{})
	},
	Rollback: func(tx *gorm.DB) error {
		return tx.Migrator().DropTable(&AuditLog{}, &AdminRefreshToken{}, &AdminUser{})
	},
}
