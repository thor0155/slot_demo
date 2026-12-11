package spins

import (
	"context"
	"time"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/model/entity"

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
type Recovery struct {
	*ticker.Loop
	spins  *Service
	age    time.Duration
	logger *zap.Logger
}

func NewRecovery(cfg *config.Config, s *Service, logger *zap.Logger) *Recovery {
	r := &Recovery{spins: s, age: cfg.RecoveryAge, logger: logger.Named("recovery")}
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
	}
}
