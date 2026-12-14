// Package balancecb takes platform's balance callbacks (pkg/providerapi
// BalanceChanged): the balance changes made outside a spin, such as top-ups
// and admin adjustments, which it pushes to the player's WebSocket. A spin
// needs no push: its result carries the balance (a win paid late by the
// recovery worker is pushed by the worker itself).
package balancecb

import (
	"context"
	"strconv"
	"time"

	"slotdemo/game/internal/protocol"
	"slotdemo/game/internal/service/infra"
	"slotdemo/game/internal/service/notify"
	"slotdemo/game/internal/service/platformclient"
	"slotdemo/pkg/providerapi"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
)

var ProvideSet = wire.NewSet(NewService)

// seenPrefix + ledger ID marks a callback taken; platform retries one for up
// to a day, so the mark lasts as long.
const (
	seenPrefix = infra.RedisPrefix + "balancecb:"
	seenTTL    = 25 * time.Hour
)

type Service struct {
	rdb      db.RedisDB
	platform *platformclient.Client
	notifier *notify.Notifier
}

func NewService(rdb db.RedisDB, pc *platformclient.Client, n *notify.Notifier) *Service {
	return &Service{rdb: rdb, platform: pc, notifier: n}
}

// Take pushes one callback to the player once. Callbacks come late and out
// of order when platform retried them, so the push carries the balance read
// now rather than the callback's BalanceAfter. An error asks platform to
// send the callback again.
func (s *Service) Take(ctx context.Context, e *providerapi.BalanceChanged) error {
	uid, err := strconv.ParseUint(e.UserID, 10, 64)
	if err != nil || e.LedgerID == "" {
		return errorx.InvalidRequestError
	}
	reason, refID := e.Type, e.LedgerID
	switch e.Type {
	case protocol.ReasonDeposit:
		refID = e.RefID // the payment order
	case protocol.ReasonAdminAdjust, protocol.ReasonBonus:
	default:
		return nil // nothing to tell the player
	}
	balance, err := s.platform.Balance(ctx, uid)
	if err != nil {
		return err
	}
	first, err := s.rdb.Client().SetNX(ctx, seenPrefix+e.LedgerID, 1, seenTTL).Result()
	if err != nil || !first {
		return errors.WithStack(err)
	}
	s.notifier.Balance(ctx, uid, balance, reason, refID)
	return nil
}
