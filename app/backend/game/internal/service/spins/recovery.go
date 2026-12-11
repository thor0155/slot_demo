package spins

import (
	"context"
	"strconv"
	"time"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/model/entity"
	"slotdemo/game/internal/protocol"
	"slotdemo/game/internal/service/notify"

	"github.com/thor0155/go-framework/ticker"
	"go.uber.org/zap"
)

const recoveryBatch = 100

// Recovery finishes rounds a spin left unfinished: after a crash, or when
// platform did not answer. A pending round may or may not have had its bet
// taken, so it is rolled back; a debited round had its bet taken and its
// feature state advanced, so its win is credited. Only rounds untouched for
// RecoveryAge are picked up, well past the time a spin can take, so the
// worker does not race a spin in progress. Workers on several nodes may pick
// the same round: every step is idempotent.
//
// A win paid here reached the player's client without its balance (a free
// spin) or with the balance it was expected to make, so the worker pushes
// the player's current balance. Not the credit's answer: a retried credit
// answers the balance of its first attempt, which later spins or deposits
// may have changed since.
type Recovery struct {
	*ticker.Loop
	spins  *Service
	push   BalancePusher
	age    time.Duration
	logger *zap.Logger
}

// BalancePusher tells a player's sessions their balance (notify.Notifier).
type BalancePusher interface {
	Balance(ctx context.Context, userID uint64, balance int64, reason, refID string)
}

func NewRecovery(cfg *config.Config, s *Service, n *notify.Notifier, logger *zap.Logger) *Recovery {
	r := &Recovery{spins: s, push: n, age: cfg.RecoveryAge, logger: logger.Named("recovery")}
	r.Loop = ticker.New("round-recovery", cfg.RecoveryInterval, r.run)
	return r
}

func (r *Recovery) run(ctx context.Context) {
	list, err := r.spins.rounds.ListUnfinished(r.spins.db(ctx), time.Now().Add(-r.age), recoveryBatch)
	if err != nil {
		r.logger.Warn("list unfinished rounds", zap.Error(err))
		return
	}
	for _, round := range list {
		was := round.Status
		var err error
		switch was {
		case entity.RoundPending:
			err = r.spins.RollBack(ctx, round)
		case entity.RoundDebited:
			err = r.spins.Settle(ctx, round)
		}
		if err != nil {
			r.logger.Warn("finish round", zap.Uint64("round", round.ID), zap.String("status", was), zap.Error(err))
			continue
		}
		r.logger.Info("finished round", zap.Uint64("round", round.ID), zap.String("was", was))
		if was == entity.RoundDebited {
			r.pushBalance(ctx, round)
		}
	}
}

// pushBalance pushes the player's current balance after a late payout. If it
// cannot be read, nothing is pushed: the next spin or reconnect shows it.
func (r *Recovery) pushBalance(ctx context.Context, round *entity.Round) {
	balance, err := r.spins.platform.Balance(ctx, round.UserID)
	if err != nil {
		r.logger.Warn("read balance for the payout push", zap.Uint64("round", round.ID), zap.Error(err))
		return
	}
	r.push.Balance(ctx, round.UserID, balance, protocol.ReasonPayout, strconv.FormatUint(round.ID, 10))
}
