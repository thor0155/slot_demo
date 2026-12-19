package platformclient

import (
	"context"
	"net"
	"testing"
	"time"

	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/service/infra"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/grpcx"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// platform is platform's wallets and reports, as mocks, behind its error
// and internal token interceptors.
type platform struct {
	platformv1.UnimplementedWalletServiceServer
	platformv1.UnimplementedReportServiceServer
	mock.Mock
}

func (p *platform) Deposit(_ context.Context, req *platformv1.DepositRequest) (*platformv1.DepositResponse, error) {
	args := p.Called(req)
	return &platformv1.DepositResponse{}, args.Error(0)
}

func (p *platform) ListDeposits(_ context.Context, req *platformv1.ListDepositsRequest) (*platformv1.ListDepositsResponse, error) {
	args := p.Called(req)
	return args.Get(0).(*platformv1.ListDepositsResponse), nil
}

// isReq matches a request equal to want.
func isReq[T proto.Message](want T) any {
	return mock.MatchedBy(func(got T) bool { return proto.Equal(want, got) })
}

func newClient(t *testing.T, p *platform, token string) *Client {
	t.Helper()
	srv := grpc.NewServer(grpc.ChainUnaryInterceptor(
		grpcx.ErrorUnaryServerInterceptor(zap.NewNop()),
		grpcx.InternalTokenUnaryServerInterceptor("s3cret"),
	))
	platformv1.RegisterWalletServiceServer(srv, p)
	platformv1.RegisterReportServiceServer(srv, p)
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	c, err := dial(&config.Config{PlatformGrpcAddr: "passthrough:///bufnet", CreditTimeout: time.Second}, infra.InternalToken(token),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }))
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestDepositSendsTheOrder(t *testing.T) {
	p := &platform{}
	p.On("Deposit", isReq(&platformv1.DepositRequest{UserId: 42, OrderId: "17", Amount: 550000, Remark: "pack_500"})).
		Return(nil).Once()
	require.NoError(t, newClient(t, p, "s3cret").Deposit(context.Background(), 42, "17", 550000, "pack_500"))
	p.AssertExpectations(t)
}

// A refusal and a wrong token reach the caller as errors: the order stays
// uncredited.
func TestDepositErrors(t *testing.T) {
	p := &platform{}
	p.On("Deposit", mock.Anything).Return(errorx.Errorf(errorx.ErrorCodeConflict, "order already credited with another player or amount"))
	err := newClient(t, p, "s3cret").Deposit(context.Background(), 1, "17", 1, "")
	assert.ErrorContains(t, err, "platform deposit")
	assert.ErrorContains(t, err, "order already credited with another player or amount")

	err = newClient(t, &platform{}, "wrong").Deposit(context.Background(), 1, "17", 1, "")
	assert.ErrorContains(t, err, "platform deposit")
}

func TestDepositsPages(t *testing.T) {
	at := time.Date(2026, 12, 10, 1, 0, 0, 0, time.UTC)
	p := &platform{}
	p.On("ListDeposits", isReq(&platformv1.ListDepositsRequest{From: "2026-12-09", To: "2026-12-11", Limit: 1000})).
		Return(&platformv1.ListDepositsResponse{Deposits: []*platformv1.Deposit{
			{OrderId: "1", UserId: 5, Amount: 100, LedgerId: 7, CreatedAt: timestamppb.New(at)}}, NextAfter: 7}).Once()
	p.On("ListDeposits", isReq(&platformv1.ListDepositsRequest{From: "2026-12-09", To: "2026-12-11", After: 7, Limit: 1000})).
		Return(&platformv1.ListDepositsResponse{Deposits: []*platformv1.Deposit{{OrderId: "2", Amount: 200, LedgerId: 9}}}).Once()

	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	got, err := newClient(t, p, "s3cret").Deposits(context.Background(), day(9), day(11))
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, Deposit{OrderID: "1", UserID: "5", Amount: 100, LedgerID: "7", CreatedAt: at}, got[0])
	assert.EqualValues(t, 200, got[1].Amount)
	p.AssertExpectations(t)
}
