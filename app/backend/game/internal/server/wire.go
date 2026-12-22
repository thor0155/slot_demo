package server

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/grpcserver"
	"github.com/thor0155/go-framework/httpserver"
	"github.com/thor0155/go-framework/metrics"
	"github.com/thor0155/go-framework/obj"
	"github.com/thor0155/go-framework/realtime"
)

var ProvideSet = wire.NewSet(
	// the process's Prometheus metrics, served by the HTTP server at /metrics
	metrics.ProvideSet,
	httpserver.ProvideSet,
	grpcserver.ProvideSet,
	realtime.ServerSet,
	ProvideServerObjects,
)

type Objects obj.Objects

// ProvideServerObjects: the HTTP server, the gRPC server and the WebSocket
// server with its hub. Background workers come from service.Objects.
func ProvideServerObjects(s1 *httpserver.HttpServer, s2 *grpcserver.GrpcServer, rt realtime.Objects) Objects {
	return append(Objects{s1, s2}, rt...)
}
