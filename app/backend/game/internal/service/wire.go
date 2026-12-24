// Package service wires the game service's business services.
package service

import (
	"slotdemo/game/internal/service/balancecb"
	"slotdemo/game/internal/service/demo"
	"slotdemo/game/internal/service/events"
	"slotdemo/game/internal/service/infra"
	"slotdemo/game/internal/service/notify"
	"slotdemo/game/internal/service/platformclient"
	"slotdemo/game/internal/service/rounds"
	"slotdemo/game/internal/service/sessions"
	"slotdemo/game/internal/service/settings"
	"slotdemo/game/internal/service/spins"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/obj"
	"github.com/thor0155/go-framework/outbox"
)

var ProvideSet = wire.NewSet(
	infra.ProvideSet,
	demo.ProvideSet,
	events.ProvideSet,
	notify.ProvideSet,
	settings.ProvideSet,
	platformclient.ProvideSet,
	balancecb.ProvideSet,
	spins.ProvideSet,
	rounds.ProvideSet,
	sessions.ProvideSet,
	ProvideServiceObjects,
)

type Objects obj.Objects

// ProvideServiceObjects lists the background workers the lifecycle starts
// and stops. A worker nothing depends on is only built if it is listed here.
func ProvideServiceObjects(ob *outbox.Worker, rec *spins.Recovery) Objects {
	return Objects{ob, rec}
}
