package e2ekit

import (
	"context"
	"strconv"
	"testing"
	"time"

	authv1 "slotdemo/pkg/pb/slotdemo/auth/v1"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/grpcx"
	"google.golang.org/grpc"
)

// The services' gRPC servers, which compose publishes on 127.0.0.1 only
// (docs/07-protocol.md#internal-grpc-apis).
var (
	AuthGrpcAddr     = Env("AUTH_GRPC_ADDR", "127.0.0.1:9081")
	GameGrpcAddr     = Env("GAME_GRPC_ADDR", "127.0.0.1:9082")
	PaymentGrpcAddr  = Env("PAYMENT_GRPC_ADDR", "127.0.0.1:9086")
	PlatformGrpcAddr = Env("PLATFORM_GRPC_ADDR", "127.0.0.1:9087")
)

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

// Game is a connection to game's services, called as admin does:
// gamev1.NewRoundServiceClient(e2ekit.Game(t)), say.
func Game(t *testing.T) *grpcx.ClientConn {
	t.Helper()
	return Dial(t, GameGrpcAddr, InternalToken(t))
}

// Payment is a connection to payment's services, called as admin does.
func Payment(t *testing.T) *grpcx.ClientConn {
	t.Helper()
	return Dial(t, PaymentGrpcAddr, InternalToken(t))
}

// Platform is a connection to platform's services, called as admin and
// payment do.
func Platform(t *testing.T) *grpcx.ClientConn {
	t.Helper()
	return Dial(t, PlatformGrpcAddr, InternalToken(t))
}

// PlatformWallets, PlatformGames and PlatformProviders are platform's
// services, called as admin and payment do.
func PlatformWallets(t *testing.T) platformv1.WalletServiceClient {
	t.Helper()
	return platformv1.NewWalletServiceClient(Platform(t))
}

func PlatformGames(t *testing.T) platformv1.GameServiceClient {
	t.Helper()
	return platformv1.NewGameServiceClient(Platform(t))
}

func PlatformProviders(t *testing.T) platformv1.ProviderServiceClient {
	t.Helper()
	return platformv1.NewProviderServiceClient(Platform(t))
}

// UserID is the numeric ID of a player's ID.
func UserID(t *testing.T, id string) uint64 {
	t.Helper()
	uid, err := strconv.ParseUint(id, 10, 64)
	require.NoError(t, err)
	return uid
}

// SetUserStatus bans (USER_STATUS_BANNED) or unbans (USER_STATUS_ACTIVE)
// the player with this ID through auth.
func SetUserStatus(t *testing.T, id string, status authv1.UserStatus) *authv1.User {
	t.Helper()
	res, err := AuthUsers(t).SetUserStatus(context.Background(), &authv1.SetUserStatusRequest{Id: UserID(t, id), Status: status})
	require.NoError(t, err)
	return res.GetUser()
}
