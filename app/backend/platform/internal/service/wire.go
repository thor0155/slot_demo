// Package service wires the platform service's business services.
package service

import (
	"slotdemo/platform/internal/service/callbacks"
	"slotdemo/platform/internal/service/catalog"
	"slotdemo/platform/internal/service/events"
	"slotdemo/platform/internal/service/infra"
	"slotdemo/platform/internal/service/launch"
	"slotdemo/platform/internal/service/providers"
	"slotdemo/platform/internal/service/reports"
	"slotdemo/platform/internal/service/rounds"
	"slotdemo/platform/internal/service/wallets"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/obj"
	"github.com/thor0155/go-framework/outbox"
)

var ProvideSet = wire.NewSet(
	infra.ProvideSet,
	events.ProvideSet,
	wallets.ProvideSet,
	rounds.ProvideSet,
	catalog.ProvideSet,
	launch.ProvideSet,
	providers.ProvideSet,
	callbacks.ProvideSet,
	reports.ProvideSet,
	ProvideServiceObjects,
)

type Objects obj.Objects

// ProvideServiceObjects lists the background workers the lifecycle starts
// and stops. A worker nothing depends on is only built if it is listed here.
func ProvideServiceObjects(ob *outbox.Worker, cb *callbacks.Worker, rw *reports.Worker) Objects {
	return Objects{ob, cb, rw}
}
