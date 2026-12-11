// Package spins runs the spin flow: validate → one MySQL transaction (debit
// the bet, settle the win, record the round, advance the feature state, write
// the outbox events) → reply. See docs/02-game-service.md.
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
	"slotdemo/game/internal/service/events"
	"slotdemo/game/internal/service/infra"
	"slotdemo/game/internal/service/settings"
	"slotdemo/game/internal/service/wallets"
	"slotdemo/game/internal/slot"
	"slotdemo/pkg/apierr"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/redis/go-redis/v9"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/security"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService)

// Games lists the games this service runs, by code.
var Games = map[string]*slot.Model{slot.CosmicCascade.Code: slot.CosmicCascade}

var reqIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,40}$`)

type Service struct {
	mysql    db.MysqlDB
	redis    func() redis.UniversalClient
	rounds   roundd.RoundDao
	wallets  *wallets.Service
	settings *settings.Service
	events   *events.Writer
	lockTTL  time.Duration
	rng      slot.RNG
}

func NewService(cfg *config.Config, mysql db.MysqlDB, rdb db.RedisDB, rounds roundd.RoundDao, w *wallets.Service,
	st *settings.Service, ev *events.Writer) *Service {
	return &Service{mysql: mysql, redis: rdb.Client, rounds: rounds, wallets: w, settings: st, events: ev,
		lockTTL: cfg.SpinLockTTL, rng: slot.CryptoRNG{}}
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
	if done, err := s.replay(ctx, userID, roundKey, req.ReqID); done != nil || err != nil {
		return done, err
	}

	set, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	if set.Maintenance {
		return nil, apierr.MaintenanceError
	}

	unlock, err := s.lock(ctx, userID)
	if err != nil {
		return nil, err
	}
	defer unlock()

	var out *protocol.SpinResult
	err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
		state, err := s.rounds.StateForUpdate(tx, userID, game.Code)
		if err != nil {
			return err
		}
		w, err := s.wallets.Lock(tx, userID)
		if err != nil {
			return err
		}
		// a retry may have committed while we waited for the locks
		if r, err := s.rounds.FindByReqID(tx, roundKey); err != nil || r != nil {
			if err == nil {
				out, err = resultOf(r, req.ReqID)
			}
			return err
		}

		st := slot.State{
			FreeSpinsLeft: int(state.FreeSpinsLeft), FreeSpinBet: state.FreeSpinBet,
			FreeSpinTotalWin: state.FreeSpinTotalWin, FreeSpinMultiplier: int(state.FreeSpinMultiplier),
		}
		charge := int64(0)
		if !st.InFreeSpins() {
			if !set.AllowsBet(req.Bet) {
				return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "bet not allowed")
			}
			if w.Balance < req.Bet {
				return apierr.InsufficientBalanceError
			}
			charge = req.Bet
		}
		res := game.Spin(s.rng, req.Bet, st)

		body, err := json.Marshal(res)
		if err != nil {
			return errors.WithStack(err)
		}
		round := &entity.Round{
			UserID: userID, GameCode: game.Code, ReqID: roundKey, Bet: charge, Win: res.TotalWin,
			IsFreeSpin: res.IsFreeSpin, Result: string(body), BalanceAfter: w.Balance - charge + res.TotalWin,
			CreatedAt: time.Now(),
		}
		if err := s.rounds.Create(tx, round); err != nil {
			return err
		}
		roundID := strconv.FormatUint(round.ID, 10)
		if charge > 0 {
			if _, err := s.wallets.Apply(tx, w, wallets.Change{Type: entity.LedgerBet, Amount: -charge,
				RefType: entity.RefRound, RefID: roundID, IdempotencyKey: "bet:" + roundKey}); err != nil {
				return err
			}
		}
		if res.TotalWin > 0 {
			if _, err := s.wallets.Apply(tx, w, wallets.Change{Type: entity.LedgerPayout, Amount: res.TotalWin,
				RefType: entity.RefRound, RefID: roundID, IdempotencyKey: "win:" + roundKey}); err != nil {
				return err
			}
		}

		state.FreeSpinsLeft, state.FreeSpinBet = int32(res.Next.FreeSpinsLeft), res.Next.FreeSpinBet
		state.FreeSpinTotalWin, state.FreeSpinMultiplier = res.Next.FreeSpinTotalWin, int32(res.Next.FreeSpinMultiplier)
		if err := s.rounds.SaveState(tx, state); err != nil {
			return err
		}
		if err := s.events.Add(tx, events.RoundSettled, events.RoundSettledEvent{
			RoundID: roundID, UserID: strconv.FormatUint(userID, 10), GameCode: game.Code, Bet: charge,
			Win: res.TotalWin, Multiplier: res.Multiplier, IsFreeSpin: res.IsFreeSpin, CreatedAt: round.CreatedAt,
		}); err != nil {
			return err
		}
		out = &protocol.SpinResult{ReqID: req.ReqID, RoundID: roundID, Result: res, Balance: w.Balance}
		return nil
	})
	return out, err
}

// replay returns the stored result when the round of roundKey exists.
func (s *Service) replay(ctx context.Context, userID uint64, roundKey, reqID string) (*protocol.SpinResult, error) {
	r, err := s.rounds.FindByReqID(s.db(ctx), roundKey)
	if err != nil || r == nil {
		return nil, err
	}
	return resultOf(r, reqID)
}

func resultOf(r *entity.Round, reqID string) (*protocol.SpinResult, error) {
	var res slot.Result
	if err := json.Unmarshal([]byte(r.Result), &res); err != nil {
		return nil, errors.WithStack(err)
	}
	return &protocol.SpinResult{ReqID: reqID, RoundID: strconv.FormatUint(r.ID, 10), Result: &res, Balance: r.BalanceAfter}, nil
}

// unlockScript deletes the lock only if we still own it.
var unlockScript = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then return redis.call("DEL", KEYS[1]) end
return 0`)

// lock allows one spin at a time per player, across nodes. The MySQL row
// locks already serialise settlement; this makes a second concurrent spin
// fail fast instead of queueing behind the first.
func (s *Service) lock(ctx context.Context, userID uint64) (func(), error) {
	key := infra.RedisPrefix + "spin_lock:" + strconv.FormatUint(userID, 10)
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

// State returns the player's feature state for each game.
func (s *Service) State(ctx context.Context, userID uint64) ([]protocol.GameState, error) {
	out := make([]protocol.GameState, 0, len(Games))
	for code := range Games {
		st, err := s.rounds.FindState(s.db(ctx), userID, code)
		if err != nil {
			return nil, err
		}
		g := protocol.GameState{GameCode: code}
		if st != nil {
			g.FreeSpinsLeft, g.FreeSpinBet = int(st.FreeSpinsLeft), st.FreeSpinBet
			g.FreeSpinTotalWin, g.FreeSpinMultiplier = st.FreeSpinTotalWin, int(st.FreeSpinMultiplier)
		}
		out = append(out, g)
	}
	return out, nil
}
