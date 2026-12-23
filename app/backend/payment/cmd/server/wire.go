//go:build wireinject
// +build wireinject

package main

import (
	paymentconfig "slotdemo/payment/internal/config"
	"slotdemo/payment/internal/dao"
	"slotdemo/payment/internal/handler"
	"slotdemo/payment/internal/server"
	"slotdemo/payment/internal/service"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/config"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/logger"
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
		paymentconfig.NewConfig,
		handler.ProvideSet,
		service.ProvideSet,
		dao.ProvideSet,
		server.ProvideSet,
		db.ProvideSet,
		tracing.ProvideSet,
		obj.LifecycleWithObjectsWireSet,
		obj.ProvideEmptyLifecycleOptions,
		provideObjects,
	)
	return nil, nil
}

func provideObjects(servers server.Objects, services service.Objects, db db.Objects, tr tracing.Objects) obj.Objects {
	var results obj.Objects
	results = append(results, servers...)
	results = append(results, services...)
	results = append(results, db...)
	results = append(results, tr...)
	return results
}
