// Package platformclient calls the platform service's internal API. Platform
// owns the wallets; payment only asks it to credit paid orders.
package platformclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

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
	baseURL string
	token   string
	http    *http.Client
}

func New(cfg *config.Config, token infra.InternalToken) *Client {
	return &Client{
		baseURL: strings.TrimRight(cfg.PlatformInternalURL, "/"),
		token:   string(token),
		http:    &http.Client{Timeout: cfg.CreditTimeout},
	}
}

type depositReq struct {
	OrderID string `json:"order_id"`
	Amount  int64  `json:"amount"`
	Remark  string `json:"remark,omitempty"`
}

func (c *Client) Deposit(ctx context.Context, userID uint64, orderID string, credits int64, remark string) error {
	body, _ := json.Marshal(depositReq{OrderID: orderID, Amount: credits, Remark: remark})
	url := c.baseURL + "/internal/v1/wallets/" + strconv.FormatUint(userID, 10) + "/deposit"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return errors.WithStack(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(httpx.InternalTokenHeader, c.token)
	res, err := c.http.Do(req)
	if err != nil {
		return errors.Wrap(err, "call platform deposit")
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	if res.StatusCode == http.StatusOK {
		return nil
	}
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &env)
	return errors.Newf("platform deposit: %s", describe(res.StatusCode, env.Error.Code, env.Error.Message, raw))
}

func describe(status int, code, msg string, raw []byte) string {
	if code != "" {
		return fmt.Sprintf("%d %s: %s", status, code, msg)
	}
	return fmt.Sprintf("%d %s", status, strings.TrimSpace(string(raw)))
}
