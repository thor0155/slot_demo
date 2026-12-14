// Package dao holds the data access objects of the platform service.
package dao

import (
	"slotdemo/platform/internal/dao/callbackd"
	"slotdemo/platform/internal/dao/catalogd"
	"slotdemo/platform/internal/dao/providerd"
	"slotdemo/platform/internal/dao/reportd"
	"slotdemo/platform/internal/dao/roundd"
	"slotdemo/platform/internal/dao/walletd"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	walletd.ProvideSet,
	roundd.ProvideSet,
	catalogd.ProvideSet,
	providerd.ProvideSet,
	callbackd.ProvideSet,
	reportd.ProvideSet,
)
