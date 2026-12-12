package v202612150000

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// GormMigration brings the outbox table to go-framework's outbox schema
// version 1: payload changes from JSON to MEDIUMBLOB, keeping its content
// (read it in SQL with CONVERT(payload USING utf8mb4)), and the index that
// scoped workers use is added.
var GormMigration = &gormigrate.Migration{
	ID: "202612150000",
	Migrate: func(tx *gorm.DB) error {
		if err := tx.Exec(`ALTER TABLE outbox MODIFY payload MEDIUMBLOB NOT NULL`).Error; err != nil {
			return err
		}
		return tx.Exec(`CREATE INDEX idx_outbox_topic_published_at ON outbox (topic, published_at)`).Error
	},
	Rollback: func(tx *gorm.DB) error {
		if err := tx.Exec(`DROP INDEX idx_outbox_topic_published_at ON outbox`).Error; err != nil {
			return err
		}
		// MySQL makes no JSON value from a binary string: go through text.
		if err := tx.Exec(`ALTER TABLE outbox MODIFY payload LONGTEXT CHARACTER SET utf8mb4 NOT NULL`).Error; err != nil {
			return err
		}
		return tx.Exec(`ALTER TABLE outbox MODIFY payload JSON NOT NULL`).Error
	},
}
