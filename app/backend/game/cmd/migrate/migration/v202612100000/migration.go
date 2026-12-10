package v202612100000

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

var GormMigration = &gormigrate.Migration{
	ID: "202612100000",
	Migrate: func(tx *gorm.DB) error {
		return tx.Migrator().DropTable(&PaymentOrder{})
	},
	Rollback: func(tx *gorm.DB) error {
		return tx.AutoMigrate(&PaymentOrder{})
	},
}
