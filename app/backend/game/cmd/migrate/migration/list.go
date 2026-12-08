package migration

import (
	v202612080000 "slotdemo/game/cmd/migrate/migration/v202612080000"

	"github.com/go-gormigrate/gormigrate/v2"
)

func GetGormMigrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		v202612080000.GormMigration,
	}
}

