package migration

import (
	v202612080000 "slotdemo/auth/cmd/migrate/migration/v202612080000"
	v202612200000 "slotdemo/auth/cmd/migrate/migration/v202612200000"
	v202612210000 "slotdemo/auth/cmd/migrate/migration/v202612210000"
	v202612220000 "slotdemo/auth/cmd/migrate/migration/v202612220000"
	v202612230000 "slotdemo/auth/cmd/migrate/migration/v202612230000"
	v202612290000 "slotdemo/auth/cmd/migrate/migration/v202612290000"

	"github.com/go-gormigrate/gormigrate/v2"
)

func GetGormMigrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		v202612080000.GormMigration,
		v202612200000.GormMigration,
		v202612210000.GormMigration,
		v202612220000.GormMigration,
		v202612230000.GormMigration,
		v202612290000.GormMigration,
	}
}
