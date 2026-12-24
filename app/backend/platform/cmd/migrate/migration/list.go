package migration

import (
	v202612110000 "slotdemo/platform/cmd/migrate/migration/v202612110000"
	v202612120000 "slotdemo/platform/cmd/migrate/migration/v202612120000"
	v202612130000 "slotdemo/platform/cmd/migrate/migration/v202612130000"
	v202612140000 "slotdemo/platform/cmd/migrate/migration/v202612140000"
	v202612150000 "slotdemo/platform/cmd/migrate/migration/v202612150000"
	v202612160000 "slotdemo/platform/cmd/migrate/migration/v202612160000"
	v202612170000 "slotdemo/platform/cmd/migrate/migration/v202612170000"
	v202612180000 "slotdemo/platform/cmd/migrate/migration/v202612180000"
	v202612190000 "slotdemo/platform/cmd/migrate/migration/v202612190000"
	v202612200000 "slotdemo/platform/cmd/migrate/migration/v202612200000"
	v202612210000 "slotdemo/platform/cmd/migrate/migration/v202612210000"
	v202612230000 "slotdemo/platform/cmd/migrate/migration/v202612230000"
	v202612240000 "slotdemo/platform/cmd/migrate/migration/v202612240000"

	"github.com/go-gormigrate/gormigrate/v2"
)

func GetGormMigrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		v202612110000.GormMigration,
		v202612120000.GormMigration,
		v202612130000.GormMigration,
		v202612140000.GormMigration,
		v202612150000.GormMigration,
		v202612160000.GormMigration,
		v202612170000.GormMigration,
		v202612180000.GormMigration,
		v202612190000.GormMigration,
		v202612200000.GormMigration,
		v202612210000.GormMigration,
		v202612230000.GormMigration,
		v202612240000.GormMigration,
	}
}
