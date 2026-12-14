package migration

import (
	v202612100000 "slotdemo/payment/cmd/migrate/migration/v202612100000"
	v202612200000 "slotdemo/payment/cmd/migrate/migration/v202612200000"
	v202612220000 "slotdemo/payment/cmd/migrate/migration/v202612220000"

	"github.com/go-gormigrate/gormigrate/v2"
)

func GetGormMigrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		v202612100000.GormMigration,
		v202612200000.GormMigration,
		v202612220000.GormMigration,
	}
}
