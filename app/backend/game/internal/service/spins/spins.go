// Package spins runs the spin flow. The wallet lives in platform, so a spin
// spans two systems and moves through round statuses (docs/02-game-service.md):
//
//  1. record the round as pending, with its result (game_db)
//  2. debit the bet on platform (skipped for a free spin)
//  3. advance the feature state and mark the round debited (game_db)
//  4. credit the win on platform, closing the round there
//  5. mark the round settled and write its event (game_db)
//
// If the debit is refused, the round is deleted: nothing was taken. If its
// outcome is unknown, the debit is rolled back. A failure after step 3
// leaves the credit to the recovery worker, which also finishes rounds left
// behind by a crash (see recovery.go). Every platform call is idempotent on
// a transaction ID derived from the round, so retries are safe.
package spins

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"time"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/dao/roundd"
	"slotdemo/game/internal/model/entity"
	"slotdemo/game/internal/protocol"
	"slotdemo/game/internal/service/demo"
	"slotdemo/game/internal/service/events"
	"slotdemo/game/internal/service/infra"
	"slotdemo/game/internal/service/notify"
	"slotdemo/game/internal/service/platformclient"
	"slotdemo/game/internal/service/settings"
	"slotdemo/game/internal/slot"
	"slotdemo/pkg/apierr"

	"github.com/cockroachdb/errors"
	"github.com/redis/go-redis/v9"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
	"github.com/thor0155/go-framework/security"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// Games lists the games this service runs, by code.
var Games = map[string]*slot.Model{slot.CosmicCascade.Code: slot.CosmicCascade}

var reqIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,40}$`)

type Service struct {
	mysql    db.MysqlDB
	redis    func() redis.UniversalClient
	rounds   roundd.RoundDao
	platform *platformclient.Client
	settings *settings.Service
	events   *events.Writer
	push     BalancePusher
	demo     *demo.Store
	// demoBalance is what a demo wallet starts with and a refill restores, in cents.
	demoBalance int64
	lockTTL     time.Duration
	rng         slot.RNG
	logger      *zap.Logger
}

func NewService(cfg *config.Config, mysql db.MysqlDB, rdb db.RedisDB, rounds roundd.RoundDao, pc *platformclient.Client,
	st *settings.Service, ev *events.Writer, n *notify.Notifier, ds *demo.Store, logger *zap.Logger) *Service {
	return &Service{mysql: mysql, redis: rdb.Client, rounds: rounds, platform: pc, settings: st, events: ev, push: n,
		demo: ds, demoBalance: cfg.DemoBalance * config.CreditCents,
		lockTTL: cfg.SpinLockTTL, rng: slot.CryptoRNG{}, logger: logger.Named("spins")}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

// Spin plays one spin for the player. Retrying with the same req_id returns
// the round already played instead of playing again.
func (s *Service) Spin(ctx context.Context, userID uint64, req protocol.SpinRequest) (*protocol.SpinResult, error) {
	if !reqIDPattern.MatchString(req.ReqID) {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "req_id: 8-40 characters of [A-Za-z0-9_-]")
	}
	game, ok := Games[req.GameCode]
	if !ok {
		return nil, errorx.Errorf(errorx.ErrorCodeNotFound, "unknown game")
	}
	// req_id is namespaced per player, so one player cannot collide with another
	roundKey := strconv.FormatUint(userID, 10) + ":" + req.ReqID
	if r, err := s.rounds.FindByReqID(s.db(ctx), roundKey); err != nil || r != nil {
		if err != nil {
			return nil, err
		}
		return answer(r, req.ReqID)
	}

	set, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	if set.Maintenance {
		return nil, apierr.MaintenanceError
	}

	unlock, err := s.lock(ctx, strconv.FormatUint(userID, 10))
	if err != nil {
		return nil, err
	}
	defer unlock()

	// 1. record the round
	round, res, err := s.record(ctx, userID, game, req, set, roundKey)
	if err != nil || res == nil { // res is nil when a retry had recorded the round first
		if err != nil {
			return nil, err
		}
		return answer(round, req.ReqID)
	}

	// 2. take the bet
	var balance int64
	if round.Bet > 0 {
		a, err := s.platform.Debit(ctx, txRef(round, round.DebitTxID()), round.Bet)
		if err != nil {
			return nil, s.debitFailed(ctx, round, err)
		}
		balance = a.Balance
	}

	// 3. advance the feature state
	if err := s.markDebited(ctx, round, res, balance); err != nil {
		// still pending: the recovery worker rolls the debit back
		s.logger.Warn("mark round debited", zap.Uint64("round", round.ID), zap.Error(err))
		return nil, apierr.WalletUnavailableError
	}

	// 4 and 5. pay the win and close the round. The spin has happened either
	// way (the bet is taken, the feature state advanced), so the player gets
	// its result; the recovery worker pays the win if this fails.
	if err := s.Settle(ctx, round); err != nil {
		s.logger.Warn("settle round, left to the recovery worker", zap.Uint64("round", round.ID), zap.Error(err))
	}
	return answer(round, req.ReqID)
}

// record plays the spin and stores the round as pending, under the player's
// feature state lock. It returns the round already recorded, and no result,
// when a retry recorded it first.
func (s *Service) record(ctx context.Context, userID uint64, game *slot.Model, req protocol.SpinRequest,
	set *settings.Settings, roundKey string) (*entity.Round, *slot.Result, error) {
	ref, err := security.RandomToken(18) // 24 characters of [A-Za-z0-9_-]
	if err != nil {
		return nil, nil, err
	}
	var round *entity.Round
	var res *slot.Result
	err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
		state, err := s.rounds.StateForUpdate(tx, userID, game.Code)
		if err != nil {
			return err
		}
		// a retry may have committed while we waited for the lock
		if round, err = s.rounds.FindByReqID(tx, roundKey); err != nil || round != nil {
			return err
		}
		st := stateOf(state)
		charge := int64(0)
		if !st.InFreeSpins() {
			if !set.AllowsBet(req.Bet) {
				return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "bet not allowed")
			}
			charge = req.Bet
		}
		res = game.Spin(s.rng, req.Bet, st)
		body, err := json.Marshal(res)
		if err != nil {
			return errors.WithStack(err)
		}
		now := time.Now()
		round = &entity.Round{
			UserID: userID, GameCode: game.Code, ReqID: roundKey, RoundRef: ref, Status: entity.RoundPending,
			Bet: charge, Win: res.TotalWin, IsFreeSpin: res.IsFreeSpin, Result: string(body), CreatedAt: now, UpdatedAt: now,
		}
		return s.rounds.Create(tx, round)
	})
	if err != nil {
		return nil, nil, err
	}
	return round, res, nil
}

// debitFailed handles a debit that did not succeed. A refusal took nothing,
// so the round is dropped. An unknown outcome is rolled back; if that fails
// too, the round stays pending and the recovery worker rolls it back.
func (s *Service) debitFailed(ctx context.Context, round *entity.Round, err error) error {
	if refused, ok := httpx.AsRefused(err); ok {
		if derr := s.rounds.DeletePending(s.db(ctx), round.ID); derr != nil {
			s.logger.Warn("delete refused round", zap.Uint64("round", round.ID), zap.Error(derr))
		}
		if refused.Code == apierr.CodeInsufficientBalance {
			return apierr.InsufficientBalanceError
		}
		s.logger.Error("debit refused", zap.Uint64("round", round.ID), zap.Error(err))
		return apierr.WalletUnavailableError
	}
	s.logger.Warn("debit outcome unknown, rolling back", zap.Uint64("round", round.ID), zap.Error(err))
	if rerr := s.RollBack(ctx, round); rerr != nil {
		s.logger.Warn("roll back, left to the recovery worker", zap.Uint64("round", round.ID), zap.Error(rerr))
	}
	return apierr.WalletUnavailableError
}

// markDebited advances the player's feature state by the spin and marks the
// round debited, recording the balance the spin will end with when it is
// known (a paid spin: the balance after the bet plus the win).
func (s *Service) markDebited(ctx context.Context, round *entity.Round, res *slot.Result, balance int64) error {
	if round.Bet > 0 {
		round.BalanceAfter = balance + round.Win
	}
	return s.db(ctx).Transaction(func(tx *gorm.DB) error {
		state, err := s.rounds.StateForUpdate(tx, round.UserID, round.GameCode)
		if err != nil {
			return err
		}
		ok, err := s.rounds.Transition(tx, round.ID, entity.RoundPending, entity.RoundDebited,
			map[string]any{"balance_after": round.BalanceAfter})
		if err != nil {
			return err
		}
		if !ok {
			return errors.Newf("round %d is no longer pending", round.ID)
		}
		state.FreeSpinsLeft, state.FreeSpinBet = int32(res.Next.FreeSpinsLeft), res.Next.FreeSpinBet
		state.FreeSpinTotalWin, state.FreeSpinMultiplier = res.Next.FreeSpinTotalWin, int32(res.Next.FreeSpinMultiplier)
		if err := s.rounds.SaveState(tx, state); err != nil {
			return err
		}
		round.Status = entity.RoundDebited
		return nil
	})
}

// Settle credits the win of a debited round on platform, which closes the
// round there, then marks it settled and writes its event. It is safe to run
// more than once, also concurrently: the credit is idempotent and only one
// caller moves the round to settled.
func (s *Service) Settle(ctx context.Context, round *entity.Round) error {
	a, err := s.platform.Credit(ctx, txRef(round, round.CreditTxID()), round.Win, true)
	if err != nil {
		return err
	}
	return s.db(ctx).Transaction(func(tx *gorm.DB) error {
		ok, err := s.rounds.Transition(tx, round.ID, entity.RoundDebited, entity.RoundSettled,
			map[string]any{"balance_after": a.Balance})
		if err != nil || !ok {
			return err
		}
		round.Status, round.BalanceAfter = entity.RoundSettled, a.Balance
		var res struct {
			Multiplier int `json:"multiplier_total"`
		}
		_ = json.Unmarshal([]byte(round.Result), &res) // only for the event
		return s.events.Add(tx, events.RoundSettled, events.RoundSettledEvent{
			RoundID: strconv.FormatUint(round.ID, 10), UserID: strconv.FormatUint(round.UserID, 10), GameCode: round.GameCode,
			Bet: round.Bet, Win: round.Win, Multiplier: res.Multiplier, IsFreeSpin: round.IsFreeSpin, CreatedAt: round.CreatedAt,
		})
	})
}

// RollBack cancels a pending round: it rolls back its debit on platform (a
// free spin has none) and marks it rolled back. The feature state was not
// advanced, so nothing else changes. Safe to run more than once. A bet that
// was taken and is now refunded is pushed to the player: platform sends no
// callback for a round's entries.
func (s *Service) RollBack(ctx context.Context, round *entity.Round) error {
	refunded := false
	if round.Bet > 0 {
		a, err := s.platform.Rollback(ctx, txRef(round, round.RollbackTxID()), round.DebitTxID())
		if err != nil {
			return err
		}
		refunded = a.EntryID != ""
	}
	if _, err := s.rounds.Transition(s.db(ctx), round.ID, entity.RoundPending, entity.RoundRolledBack, nil); err != nil {
		return err
	}
	if refunded {
		s.pushBalance(ctx, round, protocol.ReasonRefund)
	}
	return nil
}

// pushBalance pushes the player's current balance after a change the spin
// result did not carry. If it cannot be read, nothing is pushed: the next
// spin or reconnect shows it.
func (s *Service) pushBalance(ctx context.Context, round *entity.Round, reason string) {
	balance, err := s.platform.Balance(ctx, round.UserID)
	if err != nil {
		s.logger.Warn("read balance for a push", zap.Uint64("round", round.ID), zap.String("reason", reason), zap.Error(err))
		return
	}
	s.push.Balance(ctx, round.UserID, balance, reason, strconv.FormatUint(round.ID, 10))
}

func txRef(r *entity.Round, txID string) platformclient.TxRef {
	return platformclient.TxRef{UserID: r.UserID, GameCode: r.GameCode, RoundID: r.RoundRef, TxID: txID}
}

func stateOf(st *entity.PlayerGameState) slot.State {
	return slot.State{
		FreeSpinsLeft: int(st.FreeSpinsLeft), FreeSpinBet: st.FreeSpinBet,
		FreeSpinTotalWin: st.FreeSpinTotalWin, FreeSpinMultiplier: int(st.FreeSpinMultiplier),
	}
}

// answer replies with a recorded round: its result once the bet was taken.
// A round still pending is in progress or being rolled back. A free spin
// whose win is not paid yet has no balance to report: it is marked pending.
func answer(r *entity.Round, reqID string) (*protocol.SpinResult, error) {
	switch r.Status {
	case entity.RoundRolledBack:
		return nil, apierr.SpinCancelledError
	case entity.RoundPending:
		return nil, errorx.Errorf(errorx.ErrorCodeConflict, "spin in progress")
	}
	var res slot.Result
	if err := json.Unmarshal([]byte(r.Result), &res); err != nil {
		return nil, errors.WithStack(err)
	}
	out := &protocol.SpinResult{ReqID: reqID, RoundID: strconv.FormatUint(r.ID, 10), Result: &res, Balance: r.BalanceAfter}
	if r.Status == entity.RoundDebited && r.Bet == 0 {
		out.Balance, out.BalancePending = 0, true
	}
	return out, nil
}

// unlockScript deletes the lock only if we still own it.
var unlockScript = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then return redis.call("DEL", KEYS[1]) end
return 0`)

// lock allows one spin at a time per player (a demo session: "demo:" and its
// ID), across nodes, so a second concurrent spin fails fast instead of
// queueing behind the first.
func (s *Service) lock(ctx context.Context, who string) (func(), error) {
	key := infra.RedisPrefix + "spin_lock:" + who
	token, err := security.RandomToken(16)
	if err != nil {
		return nil, err
	}
	ok, err := s.redis().SetNX(ctx, key, token, s.lockTTL).Result()
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if !ok {
		return nil, errorx.Errorf(errorx.ErrorCodeConflict, "another spin is in progress")
	}
	return func() {
		// release even if the caller's context was cancelled
		c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = unlockScript.Run(c, s.redis(), []string{key}, token).Err()
	}, nil
}

// State returns the player's feature state in the game (one entry: a
// session plays one game).
func (s *Service) State(ctx context.Context, userID uint64, code string) ([]protocol.GameState, error) {
	if _, ok := Games[code]; !ok {
		return nil, errorx.Errorf(errorx.ErrorCodeNotFound, "unknown game")
	}
	st, err := s.rounds.FindState(s.db(ctx), userID, code)
	if err != nil {
		return nil, err
	}
	g := protocol.GameState{GameCode: code}
	if st != nil {
		g.FreeSpinsLeft, g.FreeSpinBet = int(st.FreeSpinsLeft), st.FreeSpinBet
		g.FreeSpinTotalWin, g.FreeSpinMultiplier = st.FreeSpinTotalWin, int(st.FreeSpinMultiplier)
	}
	return []protocol.GameState{g}, nil
}

// Balance returns the player's balance from platform.
func (s *Service) Balance(ctx context.Context, userID uint64) (int64, error) {
	b, err := s.platform.Balance(ctx, userID)
	if err != nil {
		s.logger.Warn("read balance", zap.Uint64("user", userID), zap.Error(err))
		return 0, apierr.WalletUnavailableError
	}
	return b, nil
}
