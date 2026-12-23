package handler_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"slotdemo/payment/cmd/migrate/migration"
	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/dao/limitd"
	"slotdemo/payment/internal/dao/orderd"
	"slotdemo/payment/internal/dao/recond"
	"slotdemo/payment/internal/dao/reportd"
	"slotdemo/payment/internal/handler"
	"slotdemo/payment/internal/model/entity"
	"slotdemo/payment/internal/service/infra"
	"slotdemo/payment/internal/service/orders"
	"slotdemo/payment/internal/service/platformclient"
	"slotdemo/payment/internal/service/recon"
	"slotdemo/payment/internal/service/reports"
	commonv1 "slotdemo/pkg/pb/slotdemo/common/v1"
	paymentv1 "slotdemo/pkg/pb/slotdemo/payment/v1"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/grpcserver"
	"github.com/thor0155/go-framework/grpcx"
	"github.com/thor0155/go-framework/testenv"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"
)

var mysqlEnv = testenv.MySQL{Init: func(g *gorm.DB) error {
	return gormigrate.New(g, gormigrate.DefaultOptions, migration.GetGormMigrations()).Migrate()
}}

func TestMain(m *testing.M) {
	code := m.Run()
	mysqlEnv.Stop()
	os.Exit(code)
}

// testDB serves the container's connection as the service's MysqlDB.
type testDB struct {
	db.MysqlDB
	g *gorm.DB
}

func (d testDB) Session() *gorm.DB { return d.g.Session(&gorm.Session{NewDB: true}) }

// provider is a payment provider with an empty statement.
type provider struct{ orders.Provider }

func (provider) Name() string { return orders.MockName }
func (provider) Statement(context.Context, time.Time, time.Time) ([]orders.StatementLine, error) {
	return nil, nil
}
func (provider) ParseNotify(*http.Request) (*orders.Notify, error) { return nil, errors.New("unused") }

// deposits is platform without deposits.
type deposits struct{}

func (deposits) Deposits(context.Context, time.Time, time.Time) ([]platformclient.Deposit, error) {
	return nil, nil
}

const token = "internal-token"

type fixture struct {
	g       *gorm.DB
	orders  paymentv1.OrderServiceClient
	reports paymentv1.ReportServiceClient
	recon   paymentv1.ReconciliationServiceClient
	dial    func(...grpc.DialOption) *grpcx.ClientConn
}

// newFixture serves the payment services, as the payment server does, on
// an in-memory listener over an emptied database.
func newFixture(t *testing.T) *fixture {
	g := mysqlEnv.DB(t)
	for _, table := range []string{"payment_orders", "report_days", "report_payment_daily", "recon_runs", "recon_items"} {
		require.NoError(t, g.Exec("DELETE FROM "+table).Error)
	}
	mysql := testDB{g: g}
	cfg := &config.Config{ReportTimezone: "Asia/Taipei", ReportCloseAfter: time.Hour, ReconTimeout: time.Minute}
	srv, err := grpcserver.New(&grpcserver.GrpcServerConfig{},
		handler.ProvideGrpcServices(
			handler.NewOrdersServer(orders.NewService(cfg, mysql, orderd.NewOrderDao(), limitd.NewLimitDao(), provider{}, nil, zap.NewNop())),
			handler.NewReportsServer(reports.NewService(cfg, mysql, reportd.NewReportDao(), zap.NewNop())),
			handler.NewReconServer(recon.NewService(cfg, mysql, recond.NewReconDao(), provider{}, deposits{}, zap.NewNop())),
		),
		handler.ProvideGrpcInterceptors(infra.InternalToken(token)), nil, nil, zaptest.NewLogger(t)) // nil: no metrics, no tracing
	require.NoError(t, err)
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.Server().Serve(lis) }()
	t.Cleanup(srv.Server().Stop)
	f := &fixture{g: g}
	f.dial = func(opts ...grpc.DialOption) *grpcx.ClientConn {
		opts = append([]grpc.DialOption{grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		})}, opts...)
		cc, err := grpcx.Dial("payment", "passthrough:///bufnet", 5*time.Second, opts...)
		require.NoError(t, err)
		t.Cleanup(func() { _ = cc.Close(context.Background()) })
		return cc
	}
	cc := f.dial(grpcx.WithInternalToken(token))
	f.orders = paymentv1.NewOrderServiceClient(cc)
	f.reports = paymentv1.NewReportServiceClient(cc)
	f.recon = paymentv1.NewReconciliationServiceClient(cc)
	return f
}

var taipei, _ = time.LoadLocation("Asia/Taipei")

// at is 1 December 2026 at hour, Taipei.
func at(hour int) time.Time { return time.Date(2026, 12, 1, hour, 0, 0, 0, taipei) }

// order stores an order of pack_100 (TWD 100, 1,000 credits) created at
// created; a paid one was paid a minute later.
func (f *fixture) order(t *testing.T, user uint64, status, trade string, created time.Time) *entity.PaymentOrder {
	o := &entity.PaymentOrder{UserID: user, PackCode: "pack_100", Amount: 100, Credits: 100000, Status: status,
		Provider: orders.MockName, ProviderTradeNo: trade, CreatedAt: created, UpdatedAt: created}
	if status == entity.OrderPaid || status == entity.OrderCredited {
		paid := created.Add(time.Minute)
		o.PaidAt = &paid
	}
	require.NoError(t, f.g.Create(o).Error)
	return o
}

func refusal(t *testing.T, err error) *grpcx.Refused {
	t.Helper()
	r, ok := grpcx.AsRefused(err)
	require.True(t, ok, "want a refusal, got %v", err)
	return r
}

func orderIDs(os []*paymentv1.Order) []uint64 {
	out := make([]uint64, len(os))
	for i, o := range os {
		out[i] = o.GetId()
	}
	return out
}

func TestListOrders(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a := f.order(t, 7, entity.OrderPending, "", at(9)).ID
	b := f.order(t, 7, entity.OrderCredited, "T-B", at(10)).ID
	c := f.order(t, 8, entity.OrderPaid, "T-C", at(11)).ID

	res, err := f.orders.ListOrders(ctx, &paymentv1.ListOrdersRequest{})
	require.NoError(t, err)
	assert.Equal(t, []uint64{c, b, a}, orderIDs(res.GetOrders()), "newest first")
	assert.EqualValues(t, 3, res.GetPage().GetTotal())
	o := res.GetOrders()[1]
	assert.EqualValues(t, 7, o.GetUserId())
	assert.Equal(t, "pack_100", o.GetPackCode())
	assert.EqualValues(t, 100, o.GetAmount())
	assert.EqualValues(t, 100000, o.GetCredits())
	assert.Equal(t, paymentv1.OrderStatus_ORDER_STATUS_CREDITED, o.GetStatus())
	assert.Equal(t, "T-B", o.GetProviderTradeNo())
	assert.True(t, at(10).Add(time.Minute).Equal(o.GetPaidAt().AsTime()))
	assert.Nil(t, o.GetCreditedAt())
	assert.True(t, at(10).Equal(o.GetCreatedAt().AsTime()))

	for name, tc := range map[string]struct {
		req  *paymentv1.ListOrdersRequest
		want []uint64
	}{
		"id":     {&paymentv1.ListOrdersRequest{Id: b}, []uint64{b}},
		"user":   {&paymentv1.ListOrdersRequest{UserId: 7}, []uint64{b, a}},
		"status": {&paymentv1.ListOrdersRequest{Status: paymentv1.OrderStatus_ORDER_STATUS_PAID}, []uint64{c}},
		"from":   {&paymentv1.ListOrdersRequest{From: timestamppb.New(at(10))}, []uint64{c, b}},
		"to":     {&paymentv1.ListOrdersRequest{To: timestamppb.New(at(10))}, []uint64{a}},
		"page":   {&paymentv1.ListOrdersRequest{Page: &commonv1.PageRequest{Page: 2, Size: 2}}, []uint64{a}},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := f.orders.ListOrders(ctx, tc.req)
			require.NoError(t, err)
			assert.Equal(t, tc.want, orderIDs(res.GetOrders()))
		})
	}

	_, err = f.orders.ListOrders(ctx, &paymentv1.ListOrdersRequest{Status: 99})
	assert.Equal(t, codes.InvalidArgument, refusal(t, err).Status)
}

func TestPaymentReport(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.order(t, 7, entity.OrderCredited, "T-1", at(9))
	f.order(t, 8, entity.OrderPending, "", at(10))

	rb, err := f.reports.RebuildReport(ctx, &paymentv1.RebuildReportRequest{From: "2026-12-01", To: "2026-12-01"})
	require.NoError(t, err)
	require.Len(t, rb.GetDays(), 1)
	assert.Equal(t, "2026-12-01", rb.GetDays()[0].GetDay())
	assert.EqualValues(t, 2, rb.GetDays()[0].GetCreated())
	assert.EqualValues(t, 1, rb.GetDays()[0].GetPaid())
	assert.EqualValues(t, 100, rb.GetDays()[0].GetPaidAmount())

	res, err := f.reports.GetPaymentReport(ctx, &paymentv1.GetPaymentReportRequest{From: "2026-11-30", To: "2026-12-01"})
	require.NoError(t, err)
	require.Len(t, res.GetRows(), 2, "every day listed")
	day := res.GetRows()[1]
	assert.Equal(t, "2026-12-01", day.GetPeriod())
	assert.EqualValues(t, 2, day.GetCreated())
	assert.EqualValues(t, 1, day.GetPaid())

	res, err = f.reports.GetPaymentReport(ctx, &paymentv1.GetPaymentReportRequest{From: "2026-12-01", To: "2026-12-31",
		Group: paymentv1.ReportGroup_REPORT_GROUP_MONTH, ByPack: true})
	require.NoError(t, err)
	require.Len(t, res.GetRows(), 1)
	assert.Equal(t, "2026-12", res.GetRows()[0].GetPeriod())
	assert.Equal(t, "pack_100", res.GetRows()[0].GetPackCode())

	for name, req := range map[string]*paymentv1.GetPaymentReportRequest{
		"no range":     {},
		"reversed":     {From: "2026-12-02", To: "2026-12-01"},
		"too long":     {From: "2020-01-01", To: "2026-12-01"},
		"unknown kind": {From: "2026-12-01", To: "2026-12-01", Group: 99},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.reports.GetPaymentReport(ctx, req)
			assert.Equal(t, codes.InvalidArgument, refusal(t, err).Status)
		})
	}
	_, err = f.reports.RebuildReport(ctx, &paymentv1.RebuildReportRequest{From: "2026-12-01", To: "2999-01-01"})
	assert.Equal(t, codes.InvalidArgument, refusal(t, err).Status, "after today")
}

func TestReconciliation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// paid here, not on the (empty) statement
	o := f.order(t, 7, entity.OrderCredited, "T-LOST", at(9))

	started, err := f.recon.StartRun(ctx, &paymentv1.StartRunRequest{Day: "2026-12-01",
		Kind: paymentv1.ReconKind_RECON_KIND_PROVIDER, Operator: "admin:1"})
	require.NoError(t, err)
	run := started.GetRun()
	assert.Equal(t, "2026-12-01", run.GetDay())
	assert.Equal(t, paymentv1.ReconKind_RECON_KIND_PROVIDER, run.GetKind())
	assert.Equal(t, "admin:1", run.GetStartedBy())
	require.Eventually(t, func() bool {
		got, err := f.recon.GetRun(ctx, &paymentv1.GetRunRequest{Id: run.GetId()})
		require.NoError(t, err)
		run = got.GetRun()
		return run.GetStatus() != paymentv1.ReconRunStatus_RECON_RUN_STATUS_RUNNING
	}, 10*time.Second, 50*time.Millisecond)
	require.Equal(t, paymentv1.ReconRunStatus_RECON_RUN_STATUS_DONE, run.GetStatus(), "run: %v", run)
	assert.EqualValues(t, 1, run.GetIssues())
	assert.NotNil(t, run.GetFinishedAt())

	items, err := f.recon.ListItems(ctx, &paymentv1.ListItemsRequest{RunId: run.GetId()})
	require.NoError(t, err)
	require.Len(t, items.GetItems(), 1)
	it := items.GetItems()[0]
	assert.Equal(t, recon.IssueNotOnStatement, it.GetIssue())
	assert.Equal(t, o.ID, it.GetOrderId())
	assert.Equal(t, "T-LOST", it.GetTradeNo())
	assert.NotEmpty(t, it.GetOursJson())
	assert.Empty(t, it.GetTheirsJson(), "the provider has no record")
	assert.Equal(t, paymentv1.ReconItemStatus_RECON_ITEM_STATUS_OPEN, it.GetStatus())
	assert.Equal(t, run.GetId(), it.GetFirstRunId())

	res, err := f.recon.ResolveItem(ctx, &paymentv1.ResolveItemRequest{Id: it.GetId(), Note: "refunded", Operator: "admin:1"})
	require.NoError(t, err)
	assert.Equal(t, paymentv1.ReconItemStatus_RECON_ITEM_STATUS_RESOLVED, res.GetItem().GetStatus())
	assert.Equal(t, "refunded", res.GetItem().GetNote())
	assert.Equal(t, "admin:1", res.GetItem().GetResolvedBy())
	_, err = f.recon.ResolveItem(ctx, &paymentv1.ResolveItemRequest{Id: it.GetId(), Note: "again", Operator: "admin:1"})
	r := refusal(t, err)
	assert.Equal(t, codes.FailedPrecondition, r.Status, "not open")
	assert.Equal(t, errorx.ErrorCodeConflict, r.ErrorCode)

	open, err := f.recon.ListItems(ctx, &paymentv1.ListItemsRequest{RunId: run.GetId(), Status: paymentv1.ReconItemStatus_RECON_ITEM_STATUS_OPEN})
	require.NoError(t, err)
	assert.Empty(t, open.GetItems())

	runs, err := f.recon.ListRuns(ctx, &paymentv1.ListRunsRequest{From: "2026-12-01", To: "2026-12-01"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, runs.GetPage().GetTotal())
	runs, err = f.recon.ListRuns(ctx, &paymentv1.ListRunsRequest{Kind: paymentv1.ReconKind_RECON_KIND_PLATFORM})
	require.NoError(t, err)
	assert.Empty(t, runs.GetRuns())

	for name, call := range map[string]func() error{
		"missing run": func() error {
			_, err := f.recon.GetRun(ctx, &paymentv1.GetRunRequest{Id: run.GetId() + 1000})
			return err
		},
		"items of a missing run": func() error {
			_, err := f.recon.ListItems(ctx, &paymentv1.ListItemsRequest{RunId: run.GetId() + 1000})
			return err
		},
		"missing item": func() error {
			_, err := f.recon.ResolveItem(ctx, &paymentv1.ResolveItemRequest{Id: it.GetId() + 1000, Note: "n", Operator: "admin:1"})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) { assert.Equal(t, codes.NotFound, refusal(t, call()).Status) })
	}

	for name, call := range map[string]func() error{
		"bad day": func() error {
			_, err := f.recon.StartRun(ctx, &paymentv1.StartRunRequest{Day: "1 Dec", Kind: 1, Operator: "admin:1"})
			return err
		},
		"no day": func() error {
			_, err := f.recon.StartRun(ctx, &paymentv1.StartRunRequest{Kind: 1, Operator: "admin:1"})
			return err
		},
		"no kind": func() error {
			_, err := f.recon.StartRun(ctx, &paymentv1.StartRunRequest{Day: "2026-12-01", Operator: "admin:1"})
			return err
		},
		"the schedule": func() error {
			_, err := f.recon.StartRun(ctx, &paymentv1.StartRunRequest{Day: "2026-12-01", Kind: 1, Operator: recond.ScheduleStarter})
			return err
		},
		"no note": func() error {
			_, err := f.recon.ResolveItem(ctx, &paymentv1.ResolveItemRequest{Id: it.GetId(), Operator: "admin:1"})
			return err
		},
		"bad from": func() error {
			_, err := f.recon.ListRuns(ctx, &paymentv1.ListRunsRequest{From: "yesterday"})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) { assert.Equal(t, codes.InvalidArgument, refusal(t, call()).Status) })
	}
}

func TestInternalToken(t *testing.T) {
	f := newFixture(t)
	for name, opts := range map[string][]grpc.DialOption{
		"missing": nil,
		"wrong":   {grpcx.WithInternalToken("wrong")},
	} {
		t.Run(name, func(t *testing.T) {
			cc := f.dial(opts...)
			_, err := paymentv1.NewOrderServiceClient(cc).ListOrders(context.Background(), &paymentv1.ListOrdersRequest{})
			assert.Equal(t, codes.PermissionDenied, refusal(t, err).Status)
			_, err = paymentv1.NewReconciliationServiceClient(cc).GetRun(context.Background(), &paymentv1.GetRunRequest{Id: 1})
			assert.Equal(t, codes.PermissionDenied, refusal(t, err).Status)
		})
	}
}
