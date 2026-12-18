package handler

import (
	"slotdemo/game/internal/service/infra"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/grpcserver"
	"github.com/thor0155/go-framework/grpcx"
	"github.com/thor0155/go-framework/httpserver"
	"github.com/thor0155/go-framework/realtime"
	"google.golang.org/grpc"
)

var ProvideSet = wire.NewSet(
	NewPlayerController,
	NewSessionController,
	NewCallbackController,
	NewWSHandler,
	NewRoundsServer,
	NewPlayersServer,
	NewSettingsServer,
	ProvideHttpRouters,
	ProvideRealtimeHandlers,
	ProvideGrpcServices,
	ProvideGrpcInterceptors,
)

func ProvideHttpRouters(p *playerController, s *sessionController, cb *callbackController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{p, s, cb}
}

func ProvideRealtimeHandlers(ws *wsHandler) realtime.HandlerRegistrars {
	return realtime.HandlerRegistrars{ws}
}

func ProvideGrpcServices(r *roundsServer, p *playersServer, s *settingsServer) grpcserver.ServiceRegistries {
	return grpcserver.ServiceRegistries{r, p, s}
}

// ProvideGrpcInterceptors requires the shared internal token on every call
// (the health service excepted).
func ProvideGrpcInterceptors(token infra.InternalToken) grpcserver.Interceptors {
	return grpcserver.Interceptors{
		Unary:  []grpc.UnaryServerInterceptor{grpcx.InternalTokenUnaryServerInterceptor(string(token))},
		Stream: []grpc.StreamServerInterceptor{grpcx.InternalTokenStreamServerInterceptor(string(token))},
	}
}
