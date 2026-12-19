// Package service wires the payment service's business services.
package service

import (
	"slotdemo/payment/internal/service/infra"
	"slotdemo/payment/internal/service/mockgw"
	"slotdemo/payment/internal/service/orders"
	"slotdemo/payment/internal/service/platformclient"
	"slotdemo/payment/internal/service/recon"
	"slotdemo/payment/internal/service/reports"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/obj"
)

var ProvideSet = wire.NewSet(
	infra.ProvideSet,
	platformclient.ProvideSet,
	orders.ProvideSet,
	mockgw.ProvideSet,
	reports.ProvideSet,
	recon.ProvideSet,
	ProvideServiceObjects,
)

type Objects obj.Objects

// ProvideServiceObjects lists the background workers the lifecycle starts
// and stops. A worker nothing depends on is only built if it is listed here.
func ProvideServiceObjects(cw *orders.CreditWorker, ew *orders.ExpiryWorker, rw *reports.Worker, rs *recon.Scheduler,
	pc platformclient.Objects) Objects {
	return append(Objects{cw, ew, rw, rs}, pc...)
}
