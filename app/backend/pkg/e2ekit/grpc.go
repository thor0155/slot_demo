package e2ekit

import (
	"context"
	"strconv"
	"testing"
	"time"

	authv1 "slotdemo/pkg/pb/slotdemo/auth/v1"

	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/grpcx"
	"google.golang.org/grpc"
)

// AuthGrpcAddr is auth's gRPC server, which compose publishes on 127.0.0.1
// only (docs/07-protocol.md#internal-grpc-apis).
var AuthGrpcAddr = Env("AUTH_GRPC_ADDR", "127.0.0.1:9081")

// Dial connects to a service's gRPC server at addr, closed when the test
// ends. Without grpcx.WithInternalToken among opts it calls as an outsider.
func Dial(t *testing.T, addr string, opts ...grpc.DialOption) *grpcx.ClientConn {
	t.Helper()
	cc, err := grpcx.Dial("e2e", addr, 15*time.Second, opts...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cc.Close(context.Background()) })
	return cc
}

// InternalToken sends the internal token, as the services do.
func InternalToken(t *testing.T) grpc.DialOption {
	t.Helper()
	return grpcx.WithInternalToken(Secret(t, "internal.token"))
}

// AuthUsers is auth's member management, called as admin does.
func AuthUsers(t *testing.T) authv1.UserServiceClient {
	t.Helper()
	return authv1.NewUserServiceClient(Dial(t, AuthGrpcAddr, InternalToken(t)))
}

// SetUserStatus bans (USER_STATUS_BANNED) or unbans (USER_STATUS_ACTIVE)
// the player with this ID through auth.
func SetUserStatus(t *testing.T, id string, status authv1.UserStatus) *authv1.User {
	t.Helper()
	uid, err := strconv.ParseUint(id, 10, 64)
	require.NoError(t, err)
	res, err := AuthUsers(t).SetUserStatus(context.Background(), &authv1.SetUserStatusRequest{Id: uid, Status: status})
	require.NoError(t, err)
	return res.GetUser()
}
