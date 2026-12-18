package monitor

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"slotdemo/admin/internal/service/upstream"
	authv1 "slotdemo/pkg/pb/slotdemo/auth/v1"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
	"google.golang.org/grpc"
)

// users answers ListUsers with fn, counting the calls.
type users struct {
	authv1.UserServiceClient
	calls atomic.Int32
	fn    func(ctx context.Context, req *authv1.ListUsersRequest) (*authv1.ListUsersResponse, error)
}

func (u *users) ListUsers(ctx context.Context, req *authv1.ListUsersRequest, _ ...grpc.CallOption) (*authv1.ListUsersResponse, error) {
	u.calls.Add(1)
	return u.fn(ctx, req)
}

// A slow auth gives up within the lookup's own deadline, and its failure is
// kept for a while: the next events do not ask it again.
func TestNicknameGivesUpOnASlowAuth(t *testing.T) {
	slow := &users{fn: func(ctx context.Context, _ *authv1.ListUsersRequest) (*authv1.ListUsersResponse, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
			return &authv1.ListUsersResponse{}, nil
		}
	}}
	s := NewService(nil, &upstream.Services{Users: slow}, zap.NewNop())

	for i := 0; i < 3; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		start := time.Now()
		assert.Empty(t, s.Nickname(ctx, "7"))
		cancel()
		assert.Less(t, time.Since(start), time.Second, "gives up within the deadline")
	}
	assert.EqualValues(t, 1, slow.calls.Load(), "the failure is kept: auth is asked once")
}

func TestNicknameIsKept(t *testing.T) {
	auth := &users{fn: func(_ context.Context, req *authv1.ListUsersRequest) (*authv1.ListUsersResponse, error) {
		assert.Equal(t, []uint64{7}, req.GetIds())
		return &authv1.ListUsersResponse{Users: []*authv1.User{{Id: 7, Nickname: "Ace"}}}, nil
	}}
	s := NewService(nil, &upstream.Services{Users: auth}, zap.NewNop())
	for i := 0; i < 2; i++ {
		assert.Equal(t, "Ace", s.Nickname(context.Background(), "7"))
	}
	assert.EqualValues(t, 1, auth.calls.Load(), "the nickname is kept: auth is asked once")
}
