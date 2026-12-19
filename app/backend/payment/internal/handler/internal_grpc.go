package handler

import (
	"context"
	"time"

	"slotdemo/payment/internal/dao/orderd"
	"slotdemo/payment/internal/dao/recond"
	"slotdemo/payment/internal/model/entity"
	"slotdemo/payment/internal/service/orders"
	"slotdemo/payment/internal/service/recon"
	"slotdemo/payment/internal/service/reports"
	paymentv1 "slotdemo/pkg/pb/slotdemo/payment/v1"
	"slotdemo/pkg/pbx"
	"slotdemo/pkg/reportday"

	"github.com/thor0155/go-framework/errorx"
	"google.golang.org/grpc"
)

// The servers here serve slotdemo.payment.v1 for the admin service on the
// gRPC port, which the gateway never routes; the internal token is checked
// by the server's interceptor (ProvideGrpcInterceptors). The request fields'
// rules are in the .proto files, checked before these run
// (docs/12-accounting.md#internal-api).

// ordersServer serves OrderService.
type ordersServer struct {
	paymentv1.UnimplementedOrderServiceServer
	orders *orders.Service
}

func NewOrdersServer(o *orders.Service) *ordersServer { return &ordersServer{orders: o} }

func (s *ordersServer) Register(r grpc.ServiceRegistrar) { paymentv1.RegisterOrderServiceServer(r, s) }

var orderStatuses = map[paymentv1.OrderStatus]string{
	paymentv1.OrderStatus_ORDER_STATUS_PENDING:  entity.OrderPending,
	paymentv1.OrderStatus_ORDER_STATUS_PAID:     entity.OrderPaid,
	paymentv1.OrderStatus_ORDER_STATUS_CREDITED: entity.OrderCredited,
	paymentv1.OrderStatus_ORDER_STATUS_FAILED:   entity.OrderFailed,
	paymentv1.OrderStatus_ORDER_STATUS_EXPIRED:  entity.OrderExpired,
}

func (s *ordersServer) ListOrders(ctx context.Context, req *paymentv1.ListOrdersRequest) (*paymentv1.ListOrdersResponse, error) {
	page := pbx.PageOf(req.GetPage())
	list, total, err := s.orders.Search(ctx, orderd.Filter{
		ID: req.GetId(), UserID: req.GetUserId(), Status: orderStatuses[req.GetStatus()],
		From: pbx.FromTimePtr(req.GetFrom()), To: pbx.FromTimePtr(req.GetTo()),
		Offset: page.Offset(), Limit: page.Size,
	})
	if err != nil {
		return nil, err
	}
	out := &paymentv1.ListOrdersResponse{Orders: make([]*paymentv1.Order, len(list)), Page: page.Info(total)}
	for i, o := range list {
		out.Orders[i] = &paymentv1.Order{
			Id: o.ID, UserId: o.UserID, PackCode: o.PackCode, Amount: o.Amount, Credits: o.Credits,
			Status: keyOf(orderStatuses, o.Status), Provider: o.Provider, ProviderTradeNo: o.ProviderTradeNo,
			CreditAttempts: uint32(max(o.CreditAttempts, 0)), NextCreditAt: pbx.TimePtr(o.NextCreditAt), CreditError: o.CreditError,
			PaidAt: pbx.TimePtr(o.PaidAt), CreditedAt: pbx.TimePtr(o.CreditedAt),
			CreatedAt: pbx.Time(o.CreatedAt), UpdatedAt: pbx.Time(o.UpdatedAt),
		}
	}
	return out, nil
}

// reportsServer serves ReportService.
type reportsServer struct {
	paymentv1.UnimplementedReportServiceServer
	reports *reports.Service
}

func NewReportsServer(r *reports.Service) *reportsServer { return &reportsServer{reports: r} }

func (s *reportsServer) Register(r grpc.ServiceRegistrar) {
	paymentv1.RegisterReportServiceServer(r, s)
}

var reportGroups = map[paymentv1.ReportGroup]string{
	paymentv1.ReportGroup_REPORT_GROUP_UNSPECIFIED: reportday.GroupDay,
	paymentv1.ReportGroup_REPORT_GROUP_DAY:         reportday.GroupDay,
	paymentv1.ReportGroup_REPORT_GROUP_MONTH:       reportday.GroupMonth,
	paymentv1.ReportGroup_REPORT_GROUP_YEAR:        reportday.GroupYear,
}

func (s *reportsServer) GetPaymentReport(ctx context.Context, req *paymentv1.GetPaymentReportRequest) (*paymentv1.GetPaymentReportResponse, error) {
	group := reportGroups[req.GetGroup()]
	r, err := reportday.ParseRange(req.GetFrom(), req.GetTo(), group)
	if err != nil {
		return nil, err
	}
	list, err := s.reports.Payments(ctx, r, group, req.GetByPack())
	if err != nil {
		return nil, err
	}
	out := &paymentv1.GetPaymentReportResponse{Rows: make([]*paymentv1.PaymentRow, len(list))}
	for i, c := range list {
		out.Rows[i] = &paymentv1.PaymentRow{
			Period: c.Period, PackCode: c.PackCode, Created: c.Created, Paid: c.Paid, PaidAmount: c.PaidAmount,
			Credited: c.Credited, CreditedCredits: c.CreditedCredits, Failed: c.Failed, Expired: c.Expired, Closed: c.Closed,
		}
	}
	return out, nil
}

func (s *reportsServer) RebuildReport(ctx context.Context, req *paymentv1.RebuildReportRequest) (*paymentv1.RebuildReportResponse, error) {
	r, err := reportday.ParseRange(req.GetFrom(), req.GetTo(), "")
	if err != nil {
		return nil, err
	}
	list, err := s.reports.RebuildRange(ctx, r)
	if err != nil {
		return nil, err
	}
	out := &paymentv1.RebuildReportResponse{Days: make([]*paymentv1.RebuiltDay, len(list))}
	for i, d := range list {
		out.Days[i] = &paymentv1.RebuiltDay{
			Day: d.Day, Status: d.Status, Created: d.Created, Paid: d.Paid, PaidAmount: d.PaidAmount,
			Credited: d.Credited, CreditedCredits: d.CreditedCredits,
		}
	}
	return out, nil
}

// reconServer serves ReconciliationService.
type reconServer struct {
	paymentv1.UnimplementedReconciliationServiceServer
	recon *recon.Service
}

func NewReconServer(r *recon.Service) *reconServer { return &reconServer{recon: r} }

func (s *reconServer) Register(r grpc.ServiceRegistrar) {
	paymentv1.RegisterReconciliationServiceServer(r, s)
}

var (
	reconKinds = map[paymentv1.ReconKind]string{
		paymentv1.ReconKind_RECON_KIND_PROVIDER: entity.ReconProvider,
		paymentv1.ReconKind_RECON_KIND_PLATFORM: entity.ReconPlatform,
	}
	runStatuses = map[paymentv1.ReconRunStatus]string{
		paymentv1.ReconRunStatus_RECON_RUN_STATUS_RUNNING: entity.RunRunning,
		paymentv1.ReconRunStatus_RECON_RUN_STATUS_DONE:    entity.RunDone,
		paymentv1.ReconRunStatus_RECON_RUN_STATUS_FAILED:  entity.RunFailed,
	}
	itemStatuses = map[paymentv1.ReconItemStatus]string{
		paymentv1.ReconItemStatus_RECON_ITEM_STATUS_OPEN:     entity.ItemOpen,
		paymentv1.ReconItemStatus_RECON_ITEM_STATUS_RESOLVED: entity.ItemResolved,
		paymentv1.ReconItemStatus_RECON_ITEM_STATUS_CLEARED:  entity.ItemCleared,
	}
)

// day reads an optional day, YYYY-MM-DD.
func day(name, s string) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, name+": YYYY-MM-DD")
	}
	return &d, nil
}

func (s *reconServer) ListRuns(ctx context.Context, req *paymentv1.ListRunsRequest) (*paymentv1.ListRunsResponse, error) {
	from, err := day("from", req.GetFrom())
	if err != nil {
		return nil, err
	}
	to, err := day("to", req.GetTo())
	if err != nil {
		return nil, err
	}
	page := pbx.PageOf(req.GetPage())
	list, total, err := s.recon.Runs(ctx, recond.RunFilter{From: from, To: to, Kind: reconKinds[req.GetKind()],
		Offset: page.Offset(), Limit: page.Size})
	if err != nil {
		return nil, err
	}
	out := &paymentv1.ListRunsResponse{Runs: make([]*paymentv1.ReconRun, len(list)), Page: page.Info(total)}
	for i, r := range list {
		out.Runs[i] = runMessage(r)
	}
	return out, nil
}

func (s *reconServer) GetRun(ctx context.Context, req *paymentv1.GetRunRequest) (*paymentv1.GetRunResponse, error) {
	r, err := s.recon.Run(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	return &paymentv1.GetRunResponse{Run: runMessage(r)}, nil
}

func (s *reconServer) StartRun(ctx context.Context, req *paymentv1.StartRunRequest) (*paymentv1.StartRunResponse, error) {
	d, err := day("day", req.GetDay())
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "day: YYYY-MM-DD")
	}
	if req.GetOperator() == recond.ScheduleStarter {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "operator: not "+recond.ScheduleStarter)
	}
	r, err := s.recon.Start(ctx, *d, reconKinds[req.GetKind()], req.GetOperator())
	if err != nil {
		return nil, err
	}
	return &paymentv1.StartRunResponse{Run: runMessage(r)}, nil
}

func (s *reconServer) ListItems(ctx context.Context, req *paymentv1.ListItemsRequest) (*paymentv1.ListItemsResponse, error) {
	list, err := s.recon.Items(ctx, req.GetRunId(), itemStatuses[req.GetStatus()])
	if err != nil {
		return nil, err
	}
	out := &paymentv1.ListItemsResponse{Items: make([]*paymentv1.ReconItem, len(list))}
	for i, it := range list {
		out.Items[i] = itemMessage(it)
	}
	return out, nil
}

func (s *reconServer) ResolveItem(ctx context.Context, req *paymentv1.ResolveItemRequest) (*paymentv1.ResolveItemResponse, error) {
	it, err := s.recon.Resolve(ctx, req.GetId(), req.GetNote(), req.GetOperator())
	if err != nil {
		return nil, err
	}
	return &paymentv1.ResolveItemResponse{Item: itemMessage(it)}, nil
}

func runMessage(r *entity.ReconRun) *paymentv1.ReconRun {
	return &paymentv1.ReconRun{
		Id: r.ID, Day: r.Day.Format(time.DateOnly), Kind: keyOf(reconKinds, r.Kind), Status: keyOf(runStatuses, r.Status),
		Matched: r.Matched, Issues: r.Issues, Cleared: r.Cleared, StartedBy: r.StartedBy, Error: r.Error,
		StartedAt: pbx.Time(r.StartedAt), FinishedAt: pbx.TimePtr(r.FinishedAt),
	}
}

func itemMessage(it *entity.ReconItem) *paymentv1.ReconItem {
	return &paymentv1.ReconItem{
		Id: it.ID, Day: it.Day.Format(time.DateOnly), Kind: keyOf(reconKinds, it.Kind), Issue: it.Issue, Key: it.ItemKey,
		OrderId: it.OrderID, TradeNo: it.TradeNo, OursJson: record(it.Ours), TheirsJson: record(it.Theirs),
		Status: keyOf(itemStatuses, it.Status), FirstRunId: it.FirstRunID, LastRunId: it.LastRunID,
		ResolvedBy: it.ResolvedBy, ResolvedAt: pbx.TimePtr(it.ResolvedAt), Note: it.Note, UpdatedAt: pbx.Time(it.UpdatedAt),
	}
}

// record is a side's record as JSON: empty when that side has none
// (stored as "" or null).
func record(s string) string {
	if s == "null" {
		return ""
	}
	return s
}

// keyOf is the enum value of a stored name; an unknown name is the zero
// value (UNSPECIFIED).
func keyOf[K comparable](m map[K]string, name string) K {
	for k, v := range m {
		if v == name {
			return k
		}
	}
	var zero K
	return zero
}
