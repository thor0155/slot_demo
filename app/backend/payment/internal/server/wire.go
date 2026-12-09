package server

import (
	"github.com/google/wire"
	"github.com/thor0155/frameworks/httpserver"
	"github.com/thor0155/frameworks/obj"
)

var ProvideSet = wire.NewSet(
	httpserver.ProvideSet,
	ProvideServerObjects,
)

type Objects obj.Objects

// ProvideServerObjects: the HTTP server. Background workers come from
// service.Objects.
func ProvideServerObjects(s1 *httpserver.HttpServer) Objects {
	return Objects{s1}
}
