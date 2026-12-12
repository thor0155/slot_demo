// Package platformclient calls the platform service's internal API, which
// owns the player wallets (docs/10-platform.md). game takes bets and pays
// wins there with debit, credit and rollback calls.
//
// An error is either a refusal (*httpx.Refused: platform answered 4xx, so
// nothing was written and retrying the same call gets the same answer) or an
// unknown outcome (timeout, network error, 5xx): the call may or may not have
// been applied, and the caller retries it with the same tx_id or rolls it back.
package platformclient

import (
	"context"
	"net/http"
	"strconv"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/service/infra"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpx"
)

var ProvideSet = wire.NewSet(New)

// Answer is the answer to a debit, credit or rollback.
type Answer struct {
	TxID    string `json:"tx_id"`
	Balance int64  `json:"balance"`
	EntryID string `json:"entry_id"`
}

// TxRef names a call: the player, the round and the call's own ID.
type TxRef struct {
	UserID   uint64
	GameCode string
	RoundID  string
	TxID     string
}

type Client struct {
	api *httpx.Client
}

func New(cfg *config.Config, token infra.InternalToken) *Client {
	return &Client{api: httpx.NewClient(cfg.PlatformInternalURL, cfg.PlatformTimeout, httpx.WithInternalToken(string(token)))}
}

func (r TxRef) body(extra map[string]any) map[string]any {
	b := map[string]any{"user_id": strconv.FormatUint(r.UserID, 10), "game_code": r.GameCode, "round_id": r.RoundID, "tx_id": r.TxID}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

// Debit takes a bet.
func (c *Client) Debit(ctx context.Context, ref TxRef, amount int64) (*Answer, error) {
	var a Answer
	return &a, c.do(ctx, http.MethodPost, "/internal/v1/rounds/debit", ref.body(map[string]any{"amount": amount}), &a)
}

// Credit pays a win; final closes the round.
func (c *Client) Credit(ctx context.Context, ref TxRef, amount int64, final bool) (*Answer, error) {
	var a Answer
	return &a, c.do(ctx, http.MethodPost, "/internal/v1/rounds/credit", ref.body(map[string]any{"amount": amount, "final": final}), &a)
}

// Rollback reverses the debit refTxID of the round.
func (c *Client) Rollback(ctx context.Context, ref TxRef, refTxID string) (*Answer, error) {
	var a Answer
	return &a, c.do(ctx, http.MethodPost, "/internal/v1/rounds/rollback", ref.body(map[string]any{"ref_tx_id": refTxID}), &a)
}

// Balance returns the player's balance, creating the wallet on first use.
func (c *Client) Balance(ctx context.Context, userID uint64) (int64, error) {
	var w struct {
		Balance int64 `json:"balance"`
	}
	err := c.do(ctx, http.MethodGet, "/internal/v1/wallets/"+strconv.FormatUint(userID, 10), nil, &w)
	return w.Balance, err
}

// Launch is what a redeemed launch token stands for (docs/11-platform-web.md).
type Launch struct {
	UserID       string `json:"user_id"`
	TokenVersion uint32 `json:"tv"`
	GameCode     string `json:"game_code"`
	Lang         string `json:"lang"`
}

// RedeemLaunch uses up a one-time launch token issued by platform.
func (c *Client) RedeemLaunch(ctx context.Context, token string) (*Launch, error) {
	var l Launch
	return &l, c.do(ctx, http.MethodPost, "/internal/v1/launch/redeem", map[string]any{"token": token}, &l)
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	return errors.Wrap(c.api.Do(ctx, method, path, body, out), "platform")
}
