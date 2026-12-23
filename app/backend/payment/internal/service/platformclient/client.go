// Package platformclient calls the platform service's internal gRPC API.
// Platform owns the wallets; payment asks it to credit paid orders, and reads
// its deposits to reconcile them.
package platformclient

import (
	"context"
	"strconv"
	"time"

	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/service/infra"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/grpcx"
	"github.com/thor0155/go-framework/metrics"
	"github.com/thor0155/go-framework/obj"
	"github.com/thor0155/go-framework/tracing"
	"google.golang.org/grpc"
)

var ProvideSet = wire.NewSet(
	New,
	ProvideObjects,
	wire.Bind(new(Wallets), new(*Client)),
	wire.Bind(new(Deposits), new(*Client)),
)

// Wallets credits paid orders to player wallets.
type Wallets interface {
	// Deposit credits an order. It is idempotent on the order ID, so a call
	// may be retried until it succeeds; an error leaves the order uncredited.
	Deposit(ctx context.Context, userID uint64, orderID string, credits int64, remark string) error
}

type Client struct {
	conn     *grpcx.ClientConn
	wallets  platformv1.WalletServiceClient
	deposits platformv1.ReportServiceClient
}

// New connects to platform's gRPC server; each call is bounded by
// CreditTimeout unless its context has a deadline. It does not connect until
// the first call. m counts and times the calls, and tr makes each a client
// span that carries the trace to platform.
func New(cfg *config.Config, token infra.InternalToken, m *metrics.Registry, tr tracing.GRPCClientBinder) (*Client, error) {
	return dial(cfg, token, grpcx.WithMetrics(m), tr.GRPCDialOption())
}

// dial is New with more options (tests).
func dial(cfg *config.Config, token infra.InternalToken, opts ...grpc.DialOption) (*Client, error) {
	opts = append([]grpc.DialOption{grpcx.WithInternalToken(string(token))}, opts...)
	cc, err := grpcx.Dial("platform", cfg.PlatformGrpcAddr, cfg.CreditTimeout, opts...)
	if err != nil {
		return nil, err
	}
	return &Client{conn: cc, wallets: platformv1.NewWalletServiceClient(cc), deposits: platformv1.NewReportServiceClient(cc)}, nil
}

type Objects obj.Objects

// ProvideObjects lists the connection, so the lifecycle closes it.
func ProvideObjects(c *Client) Objects { return Objects{c.conn} }

// Close closes the connection (tests; the lifecycle closes it in the
// service).
func (c *Client) Close() error { return c.conn.Close(context.Background()) }

func (c *Client) Deposit(ctx context.Context, userID uint64, orderID string, credits int64, remark string) error {
	_, err := c.wallets.Deposit(ctx, &platformv1.DepositRequest{UserId: userID, OrderId: orderID, Amount: credits, Remark: remark})
	return errors.Wrap(err, "platform deposit")
}

// Deposits reads platform's deposit entries, for reconciliation.
type Deposits interface {
	// Deposits is every deposit entry of the report days from to to
	// (included), in ledger order.
	Deposits(ctx context.Context, from, to time.Time) ([]Deposit, error)
}

// Deposit is one deposit entry in platform's ledger; a reconciliation
// issue keeps it as platform's side, in this JSON.
type Deposit struct {
	OrderID   string    `json:"order_id"`
	UserID    string    `json:"user_id"`
	Amount    int64     `json:"amount"` // credits, in cents
	LedgerID  string    `json:"ledger_id"`
	CreatedAt time.Time `json:"created_at"`
}

// depositPage is the size of one deposits page, the most platform gives.
const depositPage = 1000

// maxDepositPages bounds a read: 1000 pages of 1000 entries.
const maxDepositPages = 1000

func (c *Client) Deposits(ctx context.Context, from, to time.Time) ([]Deposit, error) {
	var out []Deposit
	var after uint64
	for range maxDepositPages {
		res, err := c.deposits.ListDeposits(ctx, &platformv1.ListDepositsRequest{
			From: from.Format(time.DateOnly), To: to.Format(time.DateOnly), After: after, Limit: depositPage,
		})
		if err != nil {
			return nil, errors.Wrap(err, "platform deposits")
		}
		for _, d := range res.GetDeposits() {
			out = append(out, Deposit{OrderID: d.GetOrderId(), UserID: strconv.FormatUint(d.GetUserId(), 10),
				Amount: d.GetAmount(), LedgerID: strconv.FormatUint(d.GetLedgerId(), 10), CreatedAt: d.GetCreatedAt().AsTime()})
		}
		if res.GetNextAfter() == 0 {
			return out, nil
		}
		after = res.GetNextAfter()
	}
	return nil, errors.New("platform deposits: too many pages")
}
