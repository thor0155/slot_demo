package migration

import (
	v202612080000 "slotdemo/game/cmd/migrate/migration/v202612080000"
	v202612100000 "slotdemo/game/cmd/migrate/migration/v202612100000"
	v202612120000 "slotdemo/game/cmd/migrate/migration/v202612120000"
	v202612150000 "slotdemo/game/cmd/migrate/migration/v202612150000"
	v202612230000 "slotdemo/game/cmd/migrate/migration/v202612230000"

	"github.com/go-gormigrate/gormigrate/v2"
)

func GetGormMigrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		v202612080000.GormMigration,
		v202612100000.GormMigration,
		v202612120000.GormMigration,
		v202612150000.GormMigration,
		v202612230000.GormMigration,
	}
}
