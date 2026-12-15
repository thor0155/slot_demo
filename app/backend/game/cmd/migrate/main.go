package main

import (
	"github.com/thor0155/go-framework/config"
	"go.uber.org/zap"
)

func main() {
	configHelper, err := config.NewConfigHelper("./configs", "migrate", config.GetEnvName())
	if err != nil {
		panic(err)
	}

	log, err := GenLogger(configHelper)
	if err != nil {
		panic(err)
	}
	defer func() { _ = log.Sync() }()

	config.PrintAppInfo(log)

	lifecycle, err := GenLifecycle(log, configHelper)
	if err != nil {
		log.Fatal("gen lifecycle", zap.Error(err)) // exit code 1: a deployment must see it
	}

	if err := lifecycle.Run(); err != nil {
		log.Fatal("lifecycle stopped with error", zap.Error(err))
	}
}
