package handler

import (
	"slotdemo/auth/internal/service/infra"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/grpcserver"
	"github.com/thor0155/go-framework/grpcx"
	"github.com/thor0155/go-framework/httpserver"
	"google.golang.org/grpc"
)

var ProvideSet = wire.NewSet(
	NewAuthController,
	NewMeController,
	NewUsersServer,
	ProvideHttpRouters,
	ProvideGrpcServices,
	ProvideGrpcInterceptors,
)

func ProvideHttpRouters(a *authController, m *meController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{a, m}
}

func ProvideGrpcServices(u *usersServer) grpcserver.ServiceRegistries {
	return grpcserver.ServiceRegistries{u}
}

// ProvideGrpcInterceptors requires the shared internal token on every call
// (the health service excepted).
func ProvideGrpcInterceptors(token infra.InternalToken) grpcserver.Interceptors {
	return grpcserver.Interceptors{
		Unary:  []grpc.UnaryServerInterceptor{grpcx.InternalTokenUnaryServerInterceptor(string(token))},
		Stream: []grpc.StreamServerInterceptor{grpcx.InternalTokenStreamServerInterceptor(string(token))},
	}
}
