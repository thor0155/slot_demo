// Package walletsub pushes balance changes made outside a spin (deposits,
// admin adjustments, refunds of cancelled spins) to the player's WebSocket.
// It listens to platform.wallet.changed, which platform publishes once per
// ledger entry. A spin needs no push: its result carries the balance (a win
// paid late by the recovery worker is pushed by the worker itself).
package walletsub

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"slotdemo/game/internal/protocol"
	"slotdemo/game/internal/service/notify"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/nats-io/nats.go"
	"github.com/thor0155/go-framework/mq"
	"github.com/thor0155/go-framework/obj"
	"go.uber.org/zap"
)

var ProvideSet = wire.NewSet(New)

const (
	// Subject is the platform event of one ledger entry.
	Subject = "platform.wallet.changed"
	// queue makes one game node handle each event; the push reaches the
	// player's sessions on any node.
	queue = "game-notify"
)

// event is the part of platform's payload game needs.
type event struct {
	LedgerID     string `json:"ledger_id"`
	UserID       string `json:"user_id"`
	Type         string `json:"type"`
	BalanceAfter int64  `json:"balance_after"`
	RefType      string `json:"ref_type"`
	RefID        string `json:"ref_id"`
}

var _ obj.Server = (*Subscriber)(nil)

// Subscriber is a lifecycle server: it subscribes once NATS is connected.
type Subscriber struct {
	nats     mq.NatsMQ
	notifier *notify.Notifier
	logger   *zap.Logger
	sub      *nats.Subscription
}

func New(n mq.NatsMQ, notifier *notify.Notifier, logger *zap.Logger) *Subscriber {
	return &Subscriber{nats: n, notifier: notifier, logger: logger.Named("walletsub")}
}

func (s *Subscriber) Name() string { return "wallet-subscriber" }

func (s *Subscriber) Start() {
	conn := s.nats.Conn()
	if conn == nil {
		s.logger.Warn("nats inactive, balance pushes disabled")
		return
	}
	sub, err := conn.QueueSubscribe(Subject, queue, s.handle)
	if err != nil {
		s.logger.Error("subscribe", zap.Error(errors.WithStack(err)))
		return
	}
	s.sub = sub
}

func (s *Subscriber) Close(context.Context) error {
	if s.sub != nil {
		return errors.WithStack(s.sub.Drain())
	}
	return nil
}

func (s *Subscriber) handle(m *nats.Msg) {
	var e event
	if err := json.Unmarshal(m.Data, &e); err != nil {
		s.logger.Warn("decode wallet event", zap.Error(err))
		return
	}
	reason, refID := e.Type, e.LedgerID
	switch e.Type {
	case protocol.ReasonDeposit:
		refID = e.RefID // the payment order
	case protocol.ReasonAdminAdjust, protocol.ReasonRefund:
	default:
		return // spins and signup bonuses need no push
	}
	uid, err := strconv.ParseUint(e.UserID, 10, 64)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.notifier.Balance(ctx, uid, e.BalanceAfter, reason, refID)
}
