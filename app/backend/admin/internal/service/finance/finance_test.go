package finance

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"slotdemo/admin/internal/service/upstream"
	commonv1 "slotdemo/pkg/pb/slotdemo/common/v1"
	paymentv1 "slotdemo/pkg/pb/slotdemo/payment/v1"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/errorx"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// recon is payment's reconciliation, as a mock.
type recon struct {
	paymentv1.ReconciliationServiceClient
	mock.Mock
}

func (r *recon) ListRuns(ctx context.Context, req *paymentv1.ListRunsRequest, _ ...grpc.CallOption) (*paymentv1.ListRunsResponse, error) {
	args := r.Called(ctx, req)
	return args.Get(0).(*paymentv1.ListRunsResponse), args.Error(1)
}

func (r *recon) ListItems(ctx context.Context, req *paymentv1.ListItemsRequest, _ ...grpc.CallOption) (*paymentv1.ListItemsResponse, error) {
	args := r.Called(ctx, req)
	return args.Get(0).(*paymentv1.ListItemsResponse), args.Error(1)
}

var started = time.Date(2026, 12, 2, 1, 30, 0, 0, time.UTC)

// The runs and items read as the admin web reads them: names for the
// enums, IDs as strings, a missing side's record null.
func TestReconAsTheWebReadsIt(t *testing.T) {
	r := &recon{}
	r.On("ListRuns", mock.Anything, mock.MatchedBy(func(req *paymentv1.ListRunsRequest) bool {
		return req.GetKind() == paymentv1.ReconKind_RECON_KIND_PLATFORM && req.GetFrom() == "2026-12-01" &&
			req.GetPage().GetPage() == 2
	})).Return(&paymentv1.ListRunsResponse{
		Runs: []*paymentv1.ReconRun{{Id: 3, Day: "2026-12-01", Kind: paymentv1.ReconKind_RECON_KIND_PLATFORM,
			Status: paymentv1.ReconRunStatus_RECON_RUN_STATUS_RUNNING, StartedBy: "schedule", StartedAt: timestamppb.New(started)}},
		Page: &commonv1.PageInfo{Page: 2, Size: 10, Total: 7},
	}, nil).Once()
	r.On("ListItems", mock.Anything, mock.MatchedBy(func(req *paymentv1.ListItemsRequest) bool {
		return req.GetRunId() == 3 && req.GetStatus() == paymentv1.ReconItemStatus_RECON_ITEM_STATUS_OPEN
	})).Return(&paymentv1.ListItemsResponse{Items: []*paymentv1.ReconItem{
		{Id: 9, Day: "2026-12-01", Kind: paymentv1.ReconKind_RECON_KIND_PROVIDER, Issue: "not_on_statement", OrderId: 42,
			OursJson: `{"order_id":"42"}`, Status: paymentv1.ReconItemStatus_RECON_ITEM_STATUS_OPEN, FirstRunId: 3, LastRunId: 3},
		{Id: 10, Issue: "not_paid_here", TheirsJson: `{"trade_no":"T"}`, Status: paymentv1.ReconItemStatus_RECON_ITEM_STATUS_CLEARED},
	}}, nil).Once()
	s := NewService(&upstream.Services{Recon: r}, nil)
	ctx := context.Background()

	runs, page, err := s.Runs(ctx, RunQuery{From: "2026-12-01", Kind: "platform", Page: 2, Size: 10})
	require.NoError(t, err)
	assert.EqualValues(t, 7, page.Total)
	require.Len(t, runs, 1)
	assert.Equal(t, Run{ID: "3", Day: "2026-12-01", Kind: "platform", Status: "running", StartedBy: "schedule", StartedAt: started}, runs[0])

	items, err := s.Items(ctx, 3, "open")
	require.NoError(t, err)
	require.Len(t, items, 2)
	b, err := json.Marshal(items[0])
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":"9","day":"2026-12-01","kind":"provider","issue":"not_on_statement","key":"","order_id":"42",
		"trade_no":"","ours":{"order_id":"42"},"theirs":null,"status":"open","first_run_id":"3","last_run_id":"3",
		"updated_at":"1970-01-01T00:00:00Z"}`, string(b))
	assert.Empty(t, items[1].OrderID, "no order here")
	assert.Equal(t, "null", string(items[1].Ours))
	assert.Equal(t, "cleared", items[1].Status)
	r.AssertExpectations(t)
}

// An unknown kind or status is the admin's mistake, refused before payment
// is asked.
func TestReconRefusesUnknownNames(t *testing.T) {
	r := &recon{}
	s := NewService(&upstream.Services{Recon: r}, nil)
	_, _, err := s.Runs(context.Background(), RunQuery{Kind: "bank"})
	assert.Equal(t, errorx.ErrorCodeInvalidRequest, errorx.GetCode(err))
	_, err = s.Items(context.Background(), 3, "lost")
	assert.Equal(t, errorx.ErrorCodeInvalidRequest, errorx.GetCode(err))
	_, err = s.Payments(context.Background(), Range{From: "2026-12-01", To: "2026-12-01"}, "week", false)
	assert.Equal(t, errorx.ErrorCodeInvalidRequest, errorx.GetCode(err))
	r.AssertNotCalled(t, "ListRuns", mock.Anything, mock.Anything)
	r.AssertNotCalled(t, "ListItems", mock.Anything, mock.Anything)
}
