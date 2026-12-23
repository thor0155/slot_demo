//go:build wireinject
// +build wireinject

package main

import (
	"slotdemo/admin/cmd/migrate/migration"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/cmder"
	"github.com/thor0155/go-framework/config"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/logger"
	"github.com/thor0155/go-framework/migrator"
	"github.com/thor0155/go-framework/obj"
	"github.com/thor0155/go-framework/tracing"
	"go.uber.org/zap"
)

func GenLogger(configHelper config.ConfigHelper) (*zap.Logger, error) {
	wire.Build(
		logger.ProvideSet,
	)
	return nil, nil
}

func GenLifecycle(logger *zap.Logger, configHelper config.ConfigHelper) (*obj.Lifecycle, error) {
	wire.Build(
		cmder.ProvideSet,
		migrator.NewMigrateCmder,
		migrator.NewGormMigrationCmder,
		provideCmders,
		newBootstrapRunner,
		provideRunners,
		migration.GetGormMigrations,
		db.ProvideSet,
		tracing.DisabledSet, // a migration traces nothing
		obj.LifecycleWithObjectsWireSet,
		obj.ProvideEmptyLifecycleOptions,
		provideObjects,
		provideGormProducer,
	)
	return nil, nil
}

func provideObjects(db db.Objects, cmder cmder.Objects) obj.Objects {
	var results obj.Objects
	results = append(results, cmder...)
	results = append(results, db...)
	return results
}

func provideGormProducer(mysql db.MysqlDB) migrator.GormProducerFunc {
	return mysql.Client
}
