package v202612150000

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// GormMigration stores outbox payloads as bytes (go-framework v0.2.0's
// outbox): payload changes from JSON to MEDIUMBLOB, keeping its content.
// Read a payload in SQL with CONVERT(payload USING utf8mb4).
var GormMigration = &gormigrate.Migration{
	ID: "202612150000",
	Migrate: func(tx *gorm.DB) error {
		return tx.Exec(`ALTER TABLE outbox MODIFY payload MEDIUMBLOB NOT NULL`).Error
	},
	Rollback: func(tx *gorm.DB) error {
		// MySQL makes no JSON value from a binary string: go through text.
		if err := tx.Exec(`ALTER TABLE outbox MODIFY payload LONGTEXT CHARACTER SET utf8mb4 NOT NULL`).Error; err != nil {
			return err
		}
		return tx.Exec(`ALTER TABLE outbox MODIFY payload JSON NOT NULL`).Error
	},
}
