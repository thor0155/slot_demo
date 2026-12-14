package server

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
	"github.com/thor0155/go-framework/obj"
	"github.com/thor0155/go-framework/realtime"
)

var ProvideSet = wire.NewSet(
	httpserver.ProvideSet,
	realtime.ServerSet,
	ProvideServerObjects,
)

type Objects obj.Objects

// ProvideServerObjects: the HTTP server, and the live dashboard's WebSocket
// server with its hub.
func ProvideServerObjects(s1 *httpserver.HttpServer, rt realtime.Objects) Objects {
	return append(Objects{s1}, rt...)
}
