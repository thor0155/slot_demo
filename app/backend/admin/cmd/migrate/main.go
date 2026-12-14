package main

import (
	"os"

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
	defer log.Sync()

	config.PrintAppInfo(log)

	lifecycle, err := GenLifecycle(log, configHelper)
	if err != nil {
		log.Error("gen lifecycle", zap.Error(err))
		return
	}

	if err := lifecycle.Run(); err != nil {
		log.Fatal("lifecycle stopped with error", zap.Error(err))
	}
	if failed.Load() {
		_ = log.Sync()
		os.Exit(1) // a command reported an error (logged above)
	}
}
