package server

import (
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

// ProvideServerObjects: the HTTP server and the WebSocket server with its hub.
// Background workers come from service.Objects.
func ProvideServerObjects(s1 *httpserver.HttpServer, rt realtime.Objects) Objects {
	return append(Objects{s1}, rt...)
}
