package server

import (
	"slotdemo/game/internal/service/outbox"
	"slotdemo/game/internal/service/payments"

	"github.com/google/wire"
	"github.com/thor0155/frameworks/httpserver"
	"github.com/thor0155/frameworks/obj"
	"github.com/thor0155/frameworks/realtime"
)

var ProvideSet = wire.NewSet(
	httpserver.ProvideSet,
	realtime.ServerSet,
	ProvideServerObjects,
)

type Objects obj.Objects

// ProvideServerObjects: the HTTP server, the WebSocket server with its hub,
// and the background workers.
func ProvideServerObjects(s1 *httpserver.HttpServer, rt realtime.Objects, ob *outbox.Worker, ex *payments.ExpiryWorker) Objects {
	return append(Objects{s1, ob, ex}, rt...)
}
