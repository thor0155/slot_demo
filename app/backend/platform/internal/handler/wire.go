package handler

import (
	"slotdemo/platform/internal/service/infra"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/grpcserver"
	"github.com/thor0155/go-framework/grpcx"
	"github.com/thor0155/go-framework/httpserver"
	"google.golang.org/grpc"
)

var ProvideSet = wire.NewSet(
	NewPlayerController,
	NewProviderController,
	NewWalletsServer,
	NewGamesServer,
	NewAnnouncementsServer,
	NewProvidersServer,
	NewReportsServer,
	ProvideHttpRouters,
	ProvideGrpcServices,
	ProvideGrpcInterceptors,
)

// ProvideHttpRouters: the player API and the provider API. The internal
// API is gRPC only (internal_grpc.go).
func ProvideHttpRouters(p *playerController, pv *providerController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{p, pv}
}

func ProvideGrpcServices(w *walletsServer, g *gamesServer, a *announcementsServer, pv *providersServer,
	r *reportsServer) grpcserver.ServiceRegistries {
	return grpcserver.ServiceRegistries{w, g, a, pv, r}
}

// ProvideGrpcInterceptors requires the shared internal token on every call
// (the health service excepted).
func ProvideGrpcInterceptors(token infra.InternalToken) grpcserver.Interceptors {
	return grpcserver.Interceptors{
		Unary:  []grpc.UnaryServerInterceptor{grpcx.InternalTokenUnaryServerInterceptor(string(token))},
		Stream: []grpc.StreamServerInterceptor{grpcx.InternalTokenStreamServerInterceptor(string(token))},
	}
}
