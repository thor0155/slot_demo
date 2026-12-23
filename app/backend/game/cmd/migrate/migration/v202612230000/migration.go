package v202612230000

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/thor0155/go-framework/outbox"
	"gorm.io/gorm"
)

// GormMigration brings the outbox table to go-framework's outbox schema
// version 2: the headers column, where a message keeps the trace context of
// the change that wrote it, so the trace goes on through NATS to its
// consumers (docs/08-infrastructure.md, Traces).
var GormMigration = &gormigrate.Migration{
	ID:       "202612230000",
	Migrate:  func(tx *gorm.DB) error { return outbox.AddHeaders(tx, outbox.DefaultTable) },
	Rollback: func(tx *gorm.DB) error { return outbox.DropHeaders(tx, outbox.DefaultTable) },
}
