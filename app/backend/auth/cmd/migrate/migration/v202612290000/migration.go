// Package v202612290000 adds the end of a refresh token's session: the
// latest time any token of its family may be used, however often it is
// rotated (frozen snapshot). Existing families end 30 days after their first
// token, the default of auth.sessionMaxAge when this was added, and no token
// of theirs expires after that.
package v202612290000

import (
	"github.com/cockroachdb/errors"
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

var GormMigration = &gormigrate.Migration{
	ID: "202612290000",
	Migrate: func(tx *gorm.DB) error {
		if err := tx.Exec("ALTER TABLE refresh_tokens ADD COLUMN session_expires_at DATETIME(3) NULL").Error; err != nil {
			return errors.WithStack(err)
		}
		if err := tx.Exec(`UPDATE refresh_tokens r
			JOIN (SELECT family_id, MIN(created_at) AS started FROM refresh_tokens GROUP BY family_id) f
			ON r.family_id = f.family_id
			SET r.session_expires_at = f.started + INTERVAL 30 DAY,
				r.expires_at = LEAST(r.expires_at, f.started + INTERVAL 30 DAY)`).Error; err != nil {
			return errors.WithStack(err)
		}
		return nil
	},
	Rollback: func(tx *gorm.DB) error {
		if err := tx.Exec("ALTER TABLE refresh_tokens DROP COLUMN session_expires_at").Error; err != nil {
			return errors.WithStack(err)
		}
		return nil
	},
}
