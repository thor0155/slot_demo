// Package dao holds the data access objects of the game service.
package dao

import (
	"slotdemo/game/internal/dao/roundd"
	"slotdemo/game/internal/dao/settingd"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	roundd.ProvideSet,
	settingd.ProvideSet,
)
