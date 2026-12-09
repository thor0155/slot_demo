// Package dao holds the data access objects of the game service.
package dao

import (
	"slotdemo/game/internal/dao/outboxd"
	"slotdemo/game/internal/dao/paymentd"
	"slotdemo/game/internal/dao/roundd"
	"slotdemo/game/internal/dao/settingd"
	"slotdemo/game/internal/dao/walletd"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	walletd.ProvideSet,
	roundd.ProvideSet,
	paymentd.ProvideSet,
	outboxd.ProvideSet,
	settingd.ProvideSet,
)
