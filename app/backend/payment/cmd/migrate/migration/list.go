package migration

import (
	v202612100000 "slotdemo/payment/cmd/migrate/migration/v202612100000"

	"github.com/go-gormigrate/gormigrate/v2"
)

func GetGormMigrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		v202612100000.GormMigration,
	}
}
