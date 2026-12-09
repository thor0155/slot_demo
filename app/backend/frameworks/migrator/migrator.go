package migrator

import "github.com/thor0155/frameworks/cmder"

type MigrationRunner interface {
	Run(ctx cmder.CmderContext)
}
