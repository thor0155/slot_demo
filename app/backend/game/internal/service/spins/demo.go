package spins

// Demo play (docs/02-game-service.md#demo-play): the same games, bets and
// maintenance as real play, on a demo wallet in Redis (package demo). A demo
// spin calls no platform API and writes no round or event, so nothing of it
// reaches a balance, the ledger or a report.

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"slotdemo/game/internal/protocol"
	"slotdemo/game/internal/service/demo"
	"slotdemo/pkg/apierr"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/errorx"
)

// DemoCreditsLeftError: a refill is only for a demo wallet that cannot pay
// the smallest bet.
var DemoCreditsLeftError = errorx.NewCodeError(errorx.ErrorCodeConflict, "demo credits left: a refill is for when they run out")

// NewDemo opens a demo wallet with the starting demo balance, kept for ttl
// (the session's), and returns its ID.
func (s *Service) NewDemo(ctx context.Context, ttl time.Duration) (string, error) {
	return s.demo.Create(ctx, s.demoBalance, ttl)
}

// demoWallet returns the demo session's wallet; one that is gone (expired
// with its session) is InvalidToken.
func (s *Service) demoWallet(ctx context.Context, id string) (*demo.Wallet, error) {
	w, err := s.demo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if w == nil {
		return nil, errorx.InvalidTokenError
	}
	return w, nil
}

// DemoSpin plays one spin of demo session id. Retrying with the same req_id
// returns the spin already played.
func (s *Service) DemoSpin(ctx context.Context, id string, req protocol.SpinRequest) (*protocol.SpinResult, error) {
	if !reqIDPattern.MatchString(req.ReqID) {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "req_id: 8-40 characters of [A-Za-z0-9_-]")
	}
	game, ok := Games[req.GameCode]
	if !ok {
		return nil, errorx.Errorf(errorx.ErrorCodeNotFound, "unknown game")
	}
	if res, err := s.demoAnswer(ctx, id, req.ReqID); res != nil || err != nil {
		return res, err
	}
	set, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	if set.Maintenance {
		return nil, apierr.MaintenanceError
	}
	unlock, err := s.lock(ctx, "demo:"+id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	// a retry may have finished while we took the lock
	if res, err := s.demoAnswer(ctx, id, req.ReqID); res != nil || err != nil {
		return res, err
	}
	w, err := s.demoWallet(ctx, id)
	if err != nil {
		return nil, err
	}
	charge := int64(0)
	if !w.State.InFreeSpins() {
		if !set.AllowsBet(req.Bet) {
			return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "bet not allowed")
		}
		if w.Balance < req.Bet {
			return nil, apierr.InsufficientBalanceError
		}
		charge = req.Bet
	}
	res := game.Spin(s.rng, req.Bet, w.State)
	w.Balance += res.TotalWin - charge
	w.State = res.Next
	w.Spins++
	out := &protocol.SpinResult{ReqID: req.ReqID, RoundID: "demo-" + strconv.FormatUint(w.Spins, 10), Result: res, Balance: w.Balance}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if err := s.demo.SaveSpin(ctx, id, w, req.ReqID, b); err != nil {
		if errors.Is(err, demo.ErrGone) {
			return nil, errorx.InvalidTokenError
		}
		return nil, err
	}
	return out, nil
}

func (s *Service) demoAnswer(ctx context.Context, id, reqID string) (*protocol.SpinResult, error) {
	b, err := s.demo.Answer(ctx, id, reqID)
	if err != nil || b == nil {
		return nil, err
	}
	var out protocol.SpinResult
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, errors.WithStack(err)
	}
	return &out, nil
}

// DemoRefill restores the starting demo balance once the wallet cannot pay
// the smallest bet (and is not in free spins, which need none), and returns it.
func (s *Service) DemoRefill(ctx context.Context, id string) (int64, error) {
	set, err := s.settings.Get(ctx)
	if err != nil {
		return 0, err
	}
	unlock, err := s.lock(ctx, "demo:"+id)
	if err != nil {
		return 0, err
	}
	defer unlock()
	w, err := s.demoWallet(ctx, id)
	if err != nil {
		return 0, err
	}
	if w.State.InFreeSpins() || (len(set.Bets) > 0 && w.Balance >= set.Bets[0]) {
		return 0, DemoCreditsLeftError
	}
	w.Balance = s.demoBalance
	if err := s.demo.Save(ctx, id, w); err != nil {
		if errors.Is(err, demo.ErrGone) {
			return 0, errorx.InvalidTokenError
		}
		return 0, err
	}
	return w.Balance, nil
}

// DemoBalance returns the demo session's balance and feature state, for its Welcome.
func (s *Service) DemoBalance(ctx context.Context, id, code string) (int64, []protocol.GameState, error) {
	w, err := s.demoWallet(ctx, id)
	if err != nil {
		return 0, nil, err
	}
	st := w.State
	return w.Balance, []protocol.GameState{{GameCode: code, FreeSpinsLeft: st.FreeSpinsLeft, FreeSpinBet: st.FreeSpinBet,
		FreeSpinTotalWin: st.FreeSpinTotalWin, FreeSpinMultiplier: st.FreeSpinMultiplier}}, nil
}

// DemoActive reports whether the demo session's wallet is still there.
func (s *Service) DemoActive(ctx context.Context, id string) (bool, error) {
	return s.demo.Exists(ctx, id)
}
