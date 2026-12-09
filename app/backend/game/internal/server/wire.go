package server

import (
	"slotdemo/game/internal/service/outbox"
	"slotdemo/game/internal/service/payments"
	"slotdemo/pkg/frameworks/obj"
	"slotdemo/pkg/frameworks/realtime"
	"slotdemo/pkg/server/https"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	https.ProvideSet,
	realtime.ServerSet,
	ProvideServerObjects,
)

type Objects obj.Objects

// ProvideServerObjects: the HTTP server, the WebSocket server with its hub,
// and the background workers.
func ProvideServerObjects(s1 *https.HttpServer, rt realtime.Objects, ob *outbox.Worker, ex *payments.ExpiryWorker) Objects {
	return append(Objects{s1, ob, ex}, rt...)
}
