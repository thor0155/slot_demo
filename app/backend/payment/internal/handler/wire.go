package handler

import (
	"slotdemo/payment/internal/service/infra"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/grpcserver"
	"github.com/thor0155/go-framework/grpcx"
	"github.com/thor0155/go-framework/httpserver"
	"google.golang.org/grpc"
)

var ProvideSet = wire.NewSet(
	NewPlayerController,
	NewMockPayController,
	NewOrdersServer,
	NewReportsServer,
	NewReconServer,
	ProvideHttpRouters,
	ProvideGrpcServices,
	ProvideGrpcInterceptors,
)

func ProvideHttpRouters(p *playerController, m *mockPayController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{p, m}
}

func ProvideGrpcServices(o *ordersServer, r *reportsServer, rc *reconServer) grpcserver.ServiceRegistries {
	return grpcserver.ServiceRegistries{o, r, rc}
}

// ProvideGrpcInterceptors requires the shared internal token on every call
// (the health service excepted).
func ProvideGrpcInterceptors(token infra.InternalToken) grpcserver.Interceptors {
	return grpcserver.Interceptors{
		Unary:  []grpc.UnaryServerInterceptor{grpcx.InternalTokenUnaryServerInterceptor(string(token))},
		Stream: []grpc.StreamServerInterceptor{grpcx.InternalTokenStreamServerInterceptor(string(token))},
	}
}
