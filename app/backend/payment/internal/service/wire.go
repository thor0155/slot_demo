// Package service wires the payment service's business services.
package service

import (
	"slotdemo/payment/internal/service/gameclient"
	"slotdemo/payment/internal/service/infra"
	"slotdemo/payment/internal/service/orders"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/obj"
)

var ProvideSet = wire.NewSet(
	infra.ProvideSet,
	gameclient.ProvideSet,
	orders.ProvideSet,
	ProvideServiceObjects,
)

type Objects obj.Objects

// ProvideServiceObjects lists the background workers the lifecycle starts
// and stops. A worker nothing depends on is only built if it is listed here.
func ProvideServiceObjects(cw *orders.CreditWorker, ew *orders.ExpiryWorker) Objects {
	return Objects{cw, ew}
}
