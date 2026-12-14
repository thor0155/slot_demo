// Package platformclient calls the platform service's internal API. Platform
// owns the wallets; payment asks it to credit paid orders, and reads its
// deposits to reconcile them.
package platformclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/service/infra"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpx"
)

var ProvideSet = wire.NewSet(
	New,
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
	api *httpx.Client
}

func New(cfg *config.Config, token infra.InternalToken) *Client {
	return &Client{api: httpx.NewClient(cfg.PlatformInternalURL, cfg.CreditTimeout, httpx.WithInternalToken(string(token)))}
}

type depositReq struct {
	OrderID string `json:"order_id"`
	Amount  int64  `json:"amount"`
	Remark  string `json:"remark,omitempty"`
}

func (c *Client) Deposit(ctx context.Context, userID uint64, orderID string, credits int64, remark string) error {
	path := "/internal/v1/wallets/" + strconv.FormatUint(userID, 10) + "/deposit"
	err := c.api.Do(ctx, http.MethodPost, path, depositReq{OrderID: orderID, Amount: credits, Remark: remark}, nil)
	return errors.Wrap(err, "platform deposit")
}

// Deposits reads platform's deposit entries, for reconciliation.
type Deposits interface {
	// Deposits is every deposit entry of the report days from to to
	// (included), in ledger order.
	Deposits(ctx context.Context, from, to time.Time) ([]Deposit, error)
}

// Deposit is one deposit entry in platform's ledger.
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
	after := ""
	for range maxDepositPages {
		q := url.Values{"from": {from.Format(time.DateOnly)}, "to": {to.Format(time.DateOnly)},
			"limit": {strconv.Itoa(depositPage)}}
		if after != "" {
			q.Set("after", after)
		}
		var page struct {
			Deposits  []Deposit `json:"deposits"`
			NextAfter string    `json:"next_after"`
		}
		if err := c.api.Do(ctx, http.MethodGet, "/internal/v1/reports/deposits?"+q.Encode(), nil, &page); err != nil {
			return nil, errors.Wrap(err, "platform deposits")
		}
		out = append(out, page.Deposits...)
		if page.NextAfter == "" {
			return out, nil
		}
		after = page.NextAfter
	}
	return nil, errors.New("platform deposits: too many pages")
}
