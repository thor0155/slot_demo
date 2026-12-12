// Package service wires the game service's business services.
package service

import (
	"slotdemo/game/internal/service/events"
	"slotdemo/game/internal/service/infra"
	"slotdemo/game/internal/service/notify"
	"slotdemo/game/internal/service/outbox"
	"slotdemo/game/internal/service/platformclient"
	"slotdemo/game/internal/service/rounds"
	"slotdemo/game/internal/service/sessions"
	"slotdemo/game/internal/service/settings"
	"slotdemo/game/internal/service/spins"
	"slotdemo/game/internal/service/walletsub"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/obj"
)

var ProvideSet = wire.NewSet(
	infra.ProvideSet,
	events.ProvideSet,
	notify.ProvideSet,
	settings.ProvideSet,
	platformclient.ProvideSet,
	walletsub.ProvideSet,
	spins.ProvideSet,
	rounds.ProvideSet,
	sessions.ProvideSet,
	outbox.ProvideSet,
	ProvideServiceObjects,
)

type Objects obj.Objects

// ProvideServiceObjects lists the background workers the lifecycle starts
// and stops. A worker nothing depends on is only built if it is listed here.
func ProvideServiceObjects(ob *outbox.Worker, rec *spins.Recovery, ws *walletsub.Subscriber) Objects {
	return Objects{ob, rec, ws}
}
