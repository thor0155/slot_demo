// Package platformclient calls the platform service's internal API. Platform
// owns the wallets; payment only asks it to credit paid orders.
package platformclient

import (
	"context"
	"net/http"
	"strconv"

	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/service/infra"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpx"
)

var ProvideSet = wire.NewSet(
	New,
	wire.Bind(new(Wallets), new(*Client)),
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
