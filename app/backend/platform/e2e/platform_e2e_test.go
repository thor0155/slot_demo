//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/errorx"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
)

func TestHealth(t *testing.T) {
	for _, p := range []string{"/healthz", "/readyz"} {
		resp := e2ekit.Call(t, "GET", e2ekit.PlatformURL+p, nil, nil)
		require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	}
}

func TestWalletNeedsLogin(t *testing.T) {
	resp := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/wallet", nil, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/wallet", nil, e2ekit.Bearer("nope"))
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
}

// A new player's first game requests reach the wallet together (game's
// Hello and the platform site's lobby): the signup bonus is paid once.
func TestWalletConcurrentFirstUse(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	w, uid := wallets(t), e2ekit.UserID(t, p.ID)
	const n = 16
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := w.GetWallet(ctx, &platformv1.GetWalletRequest{UserId: uid})
			assert.NoError(t, err, "first wallet read failed")
		}()
	}
	wg.Wait()
	require.EqualValues(t, signupBonus, e2ekit.Balance(t, p), "balance")
	list, total := ledger(t, p, "")
	require.EqualValues(t, 1, total, "want one signup entry")
	require.Equal(t, "signup_bonus", list[0].Type, "want one signup entry")
}

// Ids start at 1: user 0 must not get a wallet (the first look creates one).
func TestInternalRejectsZeroID(t *testing.T) {
	w := wallets(t)
	_, err := w.GetWallet(ctx, &platformv1.GetWalletRequest{})
	requireRefused(t, err, codes.InvalidArgument, errorx.ErrorCodeInvalidRequest)
	_, err = w.AdjustWallet(ctx, &platformv1.AdjustWalletRequest{Kind: platformv1.AdjustKind_ADJUST_KIND_BONUS, Amount: 1,
		Reason: "x", IdempotencyKey: "zero-id-adjust", Operator: "e2e"})
	requireRefused(t, err, codes.InvalidArgument, errorx.ErrorCodeInvalidRequest)
	_, err = w.Deposit(ctx, &platformv1.DepositRequest{OrderId: "zero-id", Amount: 1})
	requireRefused(t, err, codes.InvalidArgument, errorx.ErrorCodeInvalidRequest)
}

// The first look at a wallet creates it with the signup bonus, once.
func TestSignupBonus(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	require.EqualValues(t, signupBonus, e2ekit.Balance(t, p), "balance")
	require.EqualValues(t, signupBonus, e2ekit.Balance(t, p), "second look: balance")
	list, total := ledger(t, p, "")
	require.EqualValues(t, 1, total, "ledger")
	require.Equal(t, "signup_bonus", list[0].Type, "ledger")
	require.EqualValues(t, signupBonus, list[0].Amount, "ledger")
	require.EqualValues(t, signupBonus, list[0].BalanceAfter, "ledger")
	w, err := wallets(t).GetWallet(ctx, &platformv1.GetWalletRequest{UserId: e2ekit.UserID(t, p.ID)})
	require.NoError(t, err)
	require.EqualValues(t, p.ID, strconv.FormatUint(w.GetWallet().GetUserId(), 10), "internal wallet")
	require.EqualValues(t, signupBonus, w.GetWallet().GetBalance(), "internal wallet")
}

func TestSettle(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round := roundID()
	r := s.settle(t, s.settleBody(p, round, 5*credit, 12*credit))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var got settled
	r.Into(t, &got)
	want := int64(signupBonus - 5*credit + 12*credit)
	require.EqualValues(t, want, got.Balance, "settle")
	require.NotEmpty(t, got.BetEntry, "settle %+v, want balance %d", got, want)
	require.NotEmpty(t, got.WinEntry, "settle %+v, want balance %d", got, want)
	require.EqualValues(t, want, e2ekit.Balance(t, p), "balance")

	// newest first: payout, bet, signup bonus
	list, total := ledger(t, p, "")
	require.EqualValues(t, 3, total, "ledger total")
	ref := s.game + ":" + round
	bet, win := list[1], list[0]
	require.Equal(t, "bet", bet.Type, "bet entry")
	require.EqualValues(t, -5*credit, bet.Amount, "bet entry")
	require.EqualValues(t, signupBonus-5*credit, bet.BalanceAfter, "bet entry")
	require.Equal(t, "round", bet.RefType, "bet entry")
	require.EqualValues(t, ref, bet.RefID, "bet entry")
	require.EqualValues(t, got.BetEntry, bet.ID, "bet entry")
	require.Equal(t, "payout", win.Type, "payout entry")
	require.EqualValues(t, 12*credit, win.Amount, "payout entry")
	require.EqualValues(t, want, win.BalanceAfter, "payout entry")
	require.EqualValues(t, ref, win.RefID, "payout entry")
	require.EqualValues(t, got.WinEntry, win.ID, "payout entry")
	l, n := ledger(t, p, "type=bet")
	require.EqualValues(t, 1, n, "type filter")
	require.EqualValues(t, got.BetEntry, l[0].ID, "type filter")

	// a losing round writes only the bet
	r = s.settle(t, s.settleBody(p, roundID(), 2*credit, 0))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var lose settled
	r.Into(t, &lose)
	require.EqualValues(t, want-2*credit, lose.Balance, "losing round")
	require.NotEmpty(t, lose.BetEntry, "losing round %+v", lose)
	require.Empty(t, lose.WinEntry, "losing round %+v", lose)
}

// A retry answers the first settlement, even after the balance moved on.
func TestSettleIdempotent(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	body := s.settleBody(p, roundID(), 3*credit, 7*credit)
	var first settled
	r := s.settle(t, body)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	r.Into(t, &first)

	resp := s.settle(t, s.settleBody(p, roundID(), credit, 0)) // another round in between
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)

	var again settled
	r = s.settle(t, body)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	r.Into(t, &again)
	require.EqualValues(t, first, again, "retry")
	require.EqualValues(t, signupBonus+4*credit-credit, e2ekit.Balance(t, p), "balance")
}

// Concurrent retries of one round settle it once.
func TestSettleConcurrentRetries(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	body := s.settleBody(p, roundID(), 4*credit, 9*credit)
	const n = 8
	out := make([]settled, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := s.settle(t, body)
			if !assert.Equal(t, 200, r.Status, "retry %d: %s", i, r.Raw) {
				return
			}
			r.Into(t, &out[i])
		}()
	}
	wg.Wait()
	for i := 1; i < n; i++ {
		require.EqualValues(t, out[0], out[i], "answers differ")
	}
	require.EqualValues(t, signupBonus+5*credit, e2ekit.Balance(t, p), "balance")
	_, total := ledger(t, p, "")
	require.EqualValues(t, 3, total, "ledger total")
}

// A retry that describes another settlement is refused and changes nothing.
func TestSettleConflict(t *testing.T) {
	s := newStage(t)
	p, other := s.player(t), s.player(t)
	round := roundID()
	resp := s.settle(t, s.settleBody(p, round, credit, 2*credit))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = s.settle(t, s.settleBody(p, round, credit, 3*credit))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	resp = s.settle(t, s.settleBody(p, round, 2*credit, 2*credit))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	resp = s.settle(t, s.settleBody(p, round, credit, 0))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	resp = s.settle(t, s.settleBody(other, round, credit, 2*credit))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	require.EqualValues(t, signupBonus+credit, e2ekit.Balance(t, p), "balance")
	require.EqualValues(t, signupBonus, e2ekit.Balance(t, other), "other balance")
	// the same round id in another game is another round
	b := s.settleBody(p, round, credit, 0)
	b["game_code"] = s.prov.AddGame(t, launchURL)
	resp = s.settle(t, b)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
}

// An insufficient balance settles nothing, not even the win.
func TestSettleInsufficientBalance(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round := roundID()
	resp := s.settle(t, s.settleBody(p, round, signupBonus+credit, 100*credit))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InsufficientBalance", resp.Error.Code)
	require.EqualValues(t, signupBonus, e2ekit.Balance(t, p), "balance")
	_, total := ledger(t, p, "")
	require.EqualValues(t, 1, total, "ledger total")
	// the round was not recorded, so it can be settled once affordable
	resp = s.settle(t, s.settleBody(p, round, signupBonus, 0))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	require.EqualValues(t, 0, e2ekit.Balance(t, p), "balance")
}

func TestSettleFreeSpin(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	body := s.settleBody(p, roundID(), 0, 6*credit)
	r := s.settle(t, body)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var got settled
	r.Into(t, &got)
	require.EqualValues(t, signupBonus+6*credit, got.Balance, "free spin")
	require.Empty(t, got.BetEntry, "free spin %+v", got)
	require.NotEmpty(t, got.WinEntry, "free spin %+v", got)
	var again settled
	r = s.settle(t, body)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	r.Into(t, &again)
	require.EqualValues(t, got, again, "retry")
	resp := s.settle(t, s.settleBody(p, body["round_id"].(string), credit, 6*credit))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)

	// a free spin that wins nothing writes no ledger entry
	r = s.settle(t, s.settleBody(p, roundID(), 0, 0))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var none settled
	r.Into(t, &none)
	require.EqualValues(t, signupBonus+6*credit, none.Balance, "empty round")
	require.Empty(t, none.BetEntry, "empty round %+v", none)
	require.Empty(t, none.WinEntry, "empty round %+v", none)
	_, total := ledger(t, p, "")
	require.EqualValues(t, 2, total, "ledger total")
}

// A round that moved no money is still recorded: a later retry with other
// amounts or another player is a conflict, not a second settlement.
func TestSettleEmptyRoundIsRecorded(t *testing.T) {
	s := newStage(t)
	p, other := s.player(t), s.player(t)
	round := roundID()
	resp := s.settle(t, s.settleBody(p, round, 0, 0))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = s.settle(t, s.settleBody(p, round, 0, 0)) // retry
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = s.settle(t, s.settleBody(p, round, 0, 500*credit))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	resp = s.settle(t, s.settleBody(p, round, credit, 0))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	resp = s.settle(t, s.settleBody(other, round, 0, 0))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	require.EqualValues(t, signupBonus, e2ekit.Balance(t, p), "balance")
	_, total := ledger(t, p, "")
	require.EqualValues(t, 1, total, "ledger total")
}

// Two players racing on one round ID: exactly one settles it.
func TestSettleRoundRaceAcrossPlayers(t *testing.T) {
	s := newStage(t)
	players := []e2ekit.Player{s.player(t), s.player(t), s.player(t), s.player(t)}
	for _, p := range players {
		e2ekit.Balance(t, p) // create the wallets first, so only the round is contended
	}
	round := roundID()
	status := make([]int, len(players))
	var wg sync.WaitGroup
	for i, p := range players {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := s.settle(t, s.settleBody(p, round, credit, 3*credit))
			status[i] = r.Status
			if r.Status != 200 {
				assert.Equal(t, "Conflict", r.Error.Code, "player %d: %d %s", i, r.Status, r.Raw)
			}
		}()
	}
	wg.Wait()
	winners := 0
	for i, p := range players {
		want := int64(signupBonus)
		if status[i] == 200 {
			winners++
			want += 2 * credit
		}
		require.EqualValues(t, want, e2ekit.Balance(t, p), "player %d (status %d)", i, status[i])
	}
	require.Equal(t, 1, winners, "players settling the round: %v", status)
}

func TestSettleValidation(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	for name, b := range map[string]map[string]any{
		"negative bet": s.settleBody(p, roundID(), -credit, 0),
		"negative win": s.settleBody(p, roundID(), 0, -credit),
		"bad game":     {"user_id": p.ID, "game_code": "Bad Game", "round_id": roundID(), "bet": credit},
		"bad round":    {"user_id": p.ID, "game_code": s.game, "round_id": "a:b", "bet": credit},
		"no user":      {"game_code": s.game, "round_id": roundID(), "bet": credit},
		"numeric user": {"user_id": 1, "game_code": s.game, "round_id": roundID(), "bet": credit},
	} {
		r := s.settle(t, b)
		assert.Equal(t, 400, r.Status, "%s: %s", name, r.Raw)
	}
}

func TestDeposit(t *testing.T) {
	p, other := e2ekit.NewPlayer(t, "platform"), e2ekit.NewPlayer(t, "platform")
	w, uid := wallets(t), e2ekit.UserID(t, p.ID)
	order := fmt.Sprintf("e2e-%d", time.Now().UnixNano())
	deposit := &platformv1.DepositRequest{UserId: uid, OrderId: order, Amount: 500 * credit, Remark: "top-up"}
	r, err := w.Deposit(ctx, deposit)
	require.NoError(t, err)
	first := r.GetEntry()
	require.Equal(t, platformv1.LedgerType_LEDGER_TYPE_DEPOSIT, first.GetType(), "deposit")
	require.EqualValues(t, 500*credit, first.GetAmount(), "deposit")
	require.EqualValues(t, signupBonus+500*credit, first.GetBalanceAfter(), "deposit")
	require.Equal(t, "payment", first.GetRefType(), "deposit")
	require.Equal(t, order, first.GetRefId(), "deposit")
	r, err = w.Deposit(ctx, deposit)
	require.NoError(t, err)
	require.Equal(t, first.GetId(), r.GetEntry().GetId(), "retry wrote entry")
	_, err = w.Deposit(ctx, &platformv1.DepositRequest{UserId: uid, OrderId: order, Amount: 400 * credit})
	requireRefused(t, err, codes.FailedPrecondition, errorx.ErrorCodeConflict)
	_, err = w.Deposit(ctx, &platformv1.DepositRequest{UserId: e2ekit.UserID(t, other.ID), OrderId: order, Amount: 500 * credit, Remark: "top-up"})
	requireRefused(t, err, codes.FailedPrecondition, errorx.ErrorCodeConflict)
	_, err = w.Deposit(ctx, &platformv1.DepositRequest{UserId: uid, OrderId: "bad id!", Amount: credit})
	requireRefused(t, err, codes.InvalidArgument, errorx.ErrorCodeInvalidRequest)
	_, err = w.Deposit(ctx, &platformv1.DepositRequest{UserId: uid, OrderId: order + "x"})
	requireRefused(t, err, codes.InvalidArgument, errorx.ErrorCodeInvalidRequest)
	require.EqualValues(t, signupBonus+500*credit, e2ekit.Balance(t, p), "balance")
}

func TestAdjust(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	w, uid := wallets(t), e2ekit.UserID(t, p.ID)
	key := fmt.Sprintf("e2e-adj-%d", time.Now().UnixNano())
	correction := &platformv1.AdjustWalletRequest{UserId: uid, Kind: platformv1.AdjustKind_ADJUST_KIND_CORRECTION,
		Amount: -300 * credit, Reason: "goodwill reversal", IdempotencyKey: key, Operator: "e2e"}
	r, err := w.AdjustWallet(ctx, correction)
	require.NoError(t, err)
	e := r.GetEntry()
	require.Equal(t, platformv1.LedgerType_LEDGER_TYPE_ADMIN_ADJUST, e.GetType(), "adjust")
	require.EqualValues(t, -300*credit, e.GetAmount(), "adjust")
	require.EqualValues(t, signupBonus-300*credit, e.GetBalanceAfter(), "adjust")
	_, err = w.AdjustWallet(ctx, correction) // retry
	require.NoError(t, err)
	other := proto.Clone(correction).(*platformv1.AdjustWalletRequest)
	other.Amount = -200 * credit
	_, err = w.AdjustWallet(ctx, other)
	requireRefused(t, err, codes.FailedPrecondition, errorx.ErrorCodeConflict)
	_, err = w.AdjustWallet(ctx, &platformv1.AdjustWalletRequest{UserId: uid, Kind: platformv1.AdjustKind_ADJUST_KIND_CORRECTION,
		Amount: -signupBonus, Reason: "too much", IdempotencyKey: key + "-big", Operator: "e2e"})
	requireRefused(t, err, codes.FailedPrecondition, "InsufficientBalance")
	require.EqualValues(t, signupBonus-300*credit, e2ekit.Balance(t, p), "balance")

	// the internal ledger filters by player
	list, err := w.ListLedger(ctx, &platformv1.ListLedgerRequest{UserId: uid, Type: platformv1.LedgerType_LEDGER_TYPE_ADMIN_ADJUST})
	require.NoError(t, err)
	require.EqualValues(t, 1, list.GetPage().GetTotal(), "internal ledger")
	require.Equal(t, e.GetId(), list.GetEntries()[0].GetId(), "internal ledger")

	// a bonus is a credit of its own type; a kind is required
	gift := &platformv1.AdjustWalletRequest{UserId: uid, Kind: platformv1.AdjustKind_ADJUST_KIND_BONUS, Amount: 50 * credit,
		Reason: "welcome back", IdempotencyKey: key + "-bonus", Operator: "e2e"}
	r, err = w.AdjustWallet(ctx, gift)
	require.NoError(t, err)
	e = r.GetEntry()
	require.Equal(t, platformv1.LedgerType_LEDGER_TYPE_BONUS, e.GetType(), "bonus")
	require.EqualValues(t, 50*credit, e.GetAmount(), "bonus")
	require.EqualValues(t, signupBonus-250*credit, e.GetBalanceAfter(), "bonus")
	gift.Amount, gift.IdempotencyKey = -50*credit, key+"-bonusd"
	_, err = w.AdjustWallet(ctx, gift)
	requireRefused(t, err, codes.InvalidArgument, errorx.ErrorCodeInvalidRequest)
	gift.Kind, gift.Amount = 0, 50*credit
	_, err = w.AdjustWallet(ctx, gift)
	requireRefused(t, err, codes.InvalidArgument, errorx.ErrorCodeInvalidRequest)
	// the key of a correction cannot be reused for a bonus
	other.Kind, other.Amount = platformv1.AdjustKind_ADJUST_KIND_BONUS, 300*credit
	_, err = w.AdjustWallet(ctx, other)
	requireRefused(t, err, codes.FailedPrecondition, errorx.ErrorCodeConflict)
}

// TestWalletEvents needs NATS, which the stack does not expose:
//
//	task docker:forward
//	NATS_URL=nats://127.0.0.1:14222 task platform:e2e
func TestWalletEvents(t *testing.T) {
	s := newStage(t)
	natsURL := os.Getenv("NATS_URL")
	if natsURL == "" {
		t.Skip("NATS_URL not set (run task docker:forward)")
	}
	nc, err := nats.Connect(natsURL)
	require.NoError(t, err)
	defer nc.Close()
	ch := make(chan *nats.Msg, 64)
	_, err = nc.ChanSubscribe("platform.wallet.changed", ch)
	require.NoError(t, err)
	require.NoError(t, nc.Flush())

	p := s.player(t)
	round := roundID()
	resp := s.settle(t, s.settleBody(p, round, 2*credit, 5*credit)) // creates the wallet too
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)

	want := map[string]int64{"signup_bonus": signupBonus, "bet": -2 * credit, "payout": 5 * credit}
	deadline := time.After(10 * time.Second)
	for len(want) > 0 {
		select {
		case m := <-ch:
			var ev struct {
				LedgerID     string `json:"ledger_id"`
				UserID       string `json:"user_id"`
				Type         string `json:"type"`
				Amount       int64  `json:"amount"`
				BalanceAfter int64  `json:"balance_after"`
				RefID        string `json:"ref_id"`
			}
			_ = json.Unmarshal(m.Data, &ev)
			if ev.UserID != p.ID {
				continue
			}
			a, ok := want[ev.Type]
			require.True(t, ok, "event %s", m.Data)
			require.EqualValues(t, ev.Amount, a, "event")
			require.NotEmpty(t, ev.LedgerID, "event %s", m.Data)
			if ev.Type != "signup_bonus" {
				require.Equal(t, s.game+":"+round, ev.RefID, "event ref %s", m.Data)
			}
			delete(want, ev.Type)
		case <-deadline:
			t.Fatalf("events missing: %v", want)
		}
	}
}
