// Package dao holds the data access objects of the payment service.
package dao

import (
	"slotdemo/payment/internal/dao/limitd"
	"slotdemo/payment/internal/dao/orderd"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	orderd.ProvideSet,
	limitd.ProvideSet,
)
