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
	NewInternalController,
	NewProviderController,
	NewReportsController,
	NewWalletsServer,
	NewGamesServer,
	NewAnnouncementsServer,
	NewProvidersServer,
	NewReportsServer,
	ProvideHttpRouters,
	ProvideGrpcServices,
	ProvideGrpcInterceptors,
)

func ProvideHttpRouters(p *playerController, i *internalController, pv *providerController,
	r *reportsController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{p, i, pv, r}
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
