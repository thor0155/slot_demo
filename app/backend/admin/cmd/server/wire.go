//go:build wireinject
// +build wireinject

package main

import (
	"slotdemo/admin/internal/handler"
	"slotdemo/admin/internal/server"

	"github.com/google/wire"
	"github.com/thor0155/frameworks/config"
	"github.com/thor0155/frameworks/db"
	"github.com/thor0155/frameworks/logger"
	"github.com/thor0155/frameworks/mq"
	"github.com/thor0155/frameworks/obj"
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
		handler.ProvideSet,
		server.ProvideSet,
		db.ProvideSet,
		mq.ProvideSet,
		obj.LifecycleWithObjectsWireSet,
		obj.ProvideEmptyLifecycleOptions,
		provideObjects,
	)
	return nil, nil
}

func provideObjects(servers server.Objects, db db.Objects, mq mq.Objects) obj.Objects {
	var results obj.Objects
	results = append(results, servers...)
	results = append(results, db...)
	results = append(results, mq...)
	return results
}
