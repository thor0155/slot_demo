package upstream

import (
	"context"
	"net"
	"testing"
	"time"

	authv1 "slotdemo/pkg/pb/slotdemo/auth/v1"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/grpcx"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

// users answers GetUser with err, as auth's server would (errors through
// grpcx, the internal token checked).
type users struct {
	authv1.UnimplementedUserServiceServer
	err error
}

func (u users) GetUser(context.Context, *authv1.GetUserRequest) (*authv1.GetUserResponse, error) {
	if u.err != nil {
		return nil, u.err
	}
	return &authv1.GetUserResponse{User: &authv1.UserDetail{User: &authv1.User{Id: 7}}}, nil
}

func dialUsers(t *testing.T, err error, token string) authv1.UserServiceClient {
	t.Helper()
	srv := grpc.NewServer(grpc.ChainUnaryInterceptor(
		grpcx.ErrorUnaryServerInterceptor(zap.NewNop()),
		grpcx.InternalTokenUnaryServerInterceptor("tok"),
	))
	authv1.RegisterUserServiceServer(srv, users{err: err})
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	cc, dialErr := Dial("auth", "passthrough:///bufnet", time.Second, token,
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }))
	require.NoError(t, dialErr)
	t.Cleanup(func() { _ = cc.Close(context.Background()) })
	return authv1.NewUserServiceClient(cc)
}

func TestGrpcAnswer(t *testing.T) {
	res, err := dialUsers(t, nil, "tok").GetUser(context.Background(), &authv1.GetUserRequest{Id: 7})
	require.NoError(t, err)
	assert.EqualValues(t, 7, res.GetUser().GetUser().GetId())
}

func TestGrpcRefusalsPassedOn(t *testing.T) {
	for code, err := range map[errorx.ErrorCode]error{
		errorx.ErrorCodeNotFound:       errorx.Errorf(errorx.ErrorCodeNotFound, "no such thing"),
		errorx.ErrorCodeConflict:       errorx.Errorf(errorx.ErrorCodeConflict, "no such thing"),
		errorx.ErrorCodeInvalidRequest: errorx.Errorf(errorx.ErrorCodeInvalidRequest, "no such thing"),
	} {
		_, got := dialUsers(t, err, "tok").GetUser(context.Background(), &authv1.GetUserRequest{Id: 7})
		assert.Equal(t, code, errorx.GetCode(got), code)
		assert.EqualError(t, got, "no such thing", "the service's message, as the admin web shows it")
		assert.True(t, Refused(got))
	}
}

// As for HTTP: a refusal of admin's own call (a wrong internal token) or an
// unknown outcome must reach the admin web as a 500, never as a 401 or 403.
func TestGrpcOwnFaultsAreInternal(t *testing.T) {
	cases := map[string]authv1.UserServiceClient{
		"wrong token":   dialUsers(t, nil, "nope"),
		"unavailable":   dialUsers(t, status.Error(codes.Unavailable, "down"), "tok"),
		"internal":      dialUsers(t, status.Error(codes.Internal, "boom"), "tok"),
		"unimplemented": dialUsers(t, status.Error(codes.Unimplemented, "old auth"), "tok"),
	}
	for name, c := range cases {
		_, err := c.GetUser(context.Background(), &authv1.GetUserRequest{Id: 7})
		require.Error(t, err, name)
		assert.Equal(t, errorx.ErrorCodeFailure, errorx.GetCode(err), name)
		assert.False(t, Refused(err), name)
		assert.Contains(t, err.Error(), "auth", name)
	}
}
