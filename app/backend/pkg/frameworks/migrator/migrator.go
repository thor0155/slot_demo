package migrator

import "slotdemo/pkg/frameworks/cmder"

type MigrationRunner interface {
	Run(ctx cmder.CmderContext)
}
