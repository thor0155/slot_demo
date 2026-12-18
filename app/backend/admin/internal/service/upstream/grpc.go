package upstream

import (
	"context"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/grpcx"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
)

// handedOn are the gRPC codes of a refusal handed on to the admin with its
// code and message, as passed are for HTTP: the admin asked for something
// invalid, missing, in conflict or too often. Any other refusal
// (PermissionDenied for a wrong internal token, Unauthenticated,
// Unimplemented) is admin's own fault: a 500, never mistaken by the admin
// web for its own session ending.
var handedOn = map[codes.Code]bool{
	codes.InvalidArgument:    true,
	codes.OutOfRange:         true,
	codes.NotFound:           true,
	codes.AlreadyExists:      true,
	codes.FailedPrecondition: true,
	codes.Aborted:            true,
	codes.ResourceExhausted:  true,
}

// Dial connects to a service's gRPC server at addr (host:port) with the
// internal token. Its calls answer errors as the HTTP clients do: a refusal
// handed on (Refused, errorx.GetCode reads the service's code, the message is
// the service's), or an error that becomes a 500: admin's own fault or an
// unknown outcome. It does not connect until the first call.
func Dial(name, addr string, timeout time.Duration, token string, opts ...grpc.DialOption) (*grpcx.ClientConn, error) {
	opts = append([]grpc.DialOption{
		grpcx.WithInternalToken(token),
		// outermost (WithUnaryInterceptor runs before grpcx's chained
		// interceptors), so it sees the *grpcx.Refused they make
		grpc.WithUnaryInterceptor(handOn(name)),
	}, opts...)
	return grpcx.Dial(name, addr, timeout, opts...)
}

func handOn(name string) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		err := invoker(ctx, method, req, reply, cc, opts...)
		if err == nil {
			return nil
		}
		if r, ok := grpcx.AsRefused(err); ok {
			if handedOn[r.Status] {
				return &refusal{errorx.NewCodeError(r.ErrorCode, r.Message)}
			}
			return errors.Newf("%s %s: refused: %s %s: %s", name, method, r.Status, r.ErrorCode, r.Message)
		}
		return errors.Wrap(err, name)
	}
}
