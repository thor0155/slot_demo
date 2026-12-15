//go:build e2e

package e2e

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

	"github.com/stretchr/testify/require"
)

type txAnswer struct {
	TxID    string `json:"tx_id"`
	Balance int64  `json:"balance"`
	Entry   string `json:"entry_id"`
}

func txID(name string) string { return fmt.Sprintf("%s-%d", name, time.Now().UnixNano()) }

func (s *stage) roundCall(t *testing.T, op string, body map[string]any) e2ekit.Resp {
	t.Helper()
	return s.prov.Call(t, "POST", "/rounds/"+op, body)
}

func (s *stage) debitBody(p e2ekit.Player, round, tx string, amount int64) map[string]any {
	return map[string]any{"user_id": p.ID, "game_code": s.game, "round_id": round, "tx_id": tx, "amount": amount}
}

func (s *stage) creditBody(p e2ekit.Player, round, tx string, amount int64, final bool) map[string]any {
	return map[string]any{"user_id": p.ID, "game_code": s.game, "round_id": round, "tx_id": tx, "amount": amount, "final": final}
}

func (s *stage) rollbackBody(p e2ekit.Player, round, tx, ref string) map[string]any {
	return map[string]any{"user_id": p.ID, "game_code": s.game, "round_id": round, "tx_id": tx, "ref_tx_id": ref}
}

// ok makes the call, expects 200 and returns the answer.
func (s *stage) ok(t *testing.T, op string, body map[string]any) txAnswer {
	t.Helper()
	r := s.roundCall(t, op, body)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var a txAnswer
	r.Into(t, &a)
	return a
}

// A round of one debit and two credits, the last one closing it.
func TestDebitAndCredit(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round := roundID()
	d := s.ok(t, "debit", s.debitBody(p, round, txID("d"), 5*credit))
	require.EqualValues(t, signupBonus-5*credit, d.Balance, "debit")
	require.NotEmpty(t, d.Entry, "debit %+v", d)
	c1 := s.ok(t, "credit", s.creditBody(p, round, txID("c"), 12*credit, false))
	c2 := s.ok(t, "credit", s.creditBody(p, round, txID("c"), 3*credit, true))
	want := int64(signupBonus - 5*credit + 15*credit)
	require.EqualValues(t, want-3*credit, c1.Balance, "credits")
	require.EqualValues(t, want, c2.Balance, "credits")
	require.NotEmpty(t, c2.Entry, "credits %+v %+v", c1, c2)
	require.EqualValues(t, want, e2ekit.Balance(t, p), "balance")
	list, _ := ledger(t, p, "")
	require.Equal(t, "payout", list[0].Type, "ledger")
	require.Equal(t, "bet", list[2].Type, "ledger")
	require.EqualValues(t, s.game+":"+round, list[2].RefID, "ledger")
	require.EqualValues(t, d.Entry, list[2].ID, "ledger")

	// the round is closed
	resp := s.roundCall(t, "debit", s.debitBody(p, round, txID("d"), credit))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "RoundClosed", resp.Error.Code)
	resp = s.roundCall(t, "credit", s.creditBody(p, round, txID("c"), credit, true))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "RoundClosed", resp.Error.Code)
}

// A losing round closes with a zero credit, which writes no ledger entry.
func TestCreditZero(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round := roundID()
	s.ok(t, "debit", s.debitBody(p, round, txID("d"), 2*credit))
	c := s.ok(t, "credit", s.creditBody(p, round, txID("c"), 0, true))
	require.Empty(t, c.Entry, "zero credit %+v", c)
	require.EqualValues(t, signupBonus-2*credit, c.Balance, "zero credit")
	_, n := ledger(t, p, "type=payout")
	require.EqualValues(t, 0, n)
}

// A credit opens a round that has no debit (a free round).
func TestCreditOpensRound(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	c := s.ok(t, "credit", s.creditBody(p, roundID(), txID("c"), 8*credit, true))
	require.EqualValues(t, signupBonus+8*credit, c.Balance, "credit")
}

// A retry answers the first call, even after the balance moved on; the same
// tx_id with other values is a conflict.
func TestRoundTxIdempotent(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round, tx := roundID(), txID("d")
	first := s.ok(t, "debit", s.debitBody(p, round, tx, 4*credit))
	s.ok(t, "debit", s.debitBody(p, round, txID("d"), credit)) // the balance moves on
	require.EqualValues(t, first, s.ok(t, "debit", s.debitBody(p, round, tx, 4*credit)), "retry")
	require.EqualValues(t, signupBonus-5*credit, e2ekit.Balance(t, p), "balance")
	resp := s.roundCall(t, "debit", s.debitBody(p, round, tx, 3*credit))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	resp = s.roundCall(t, "credit", s.creditBody(p, round, tx, 4*credit, false))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	resp = s.roundCall(t, "debit", s.debitBody(p, roundID(), tx, 4*credit))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
}

// Concurrent retries of one debit take the bet once.
func TestDebitConcurrentRetries(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	body := s.debitBody(p, roundID(), txID("d"), 6*credit)
	const n = 8
	answers := make([]e2ekit.Resp, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() { defer wg.Done(); answers[i] = s.roundCall(t, "debit", body) }()
	}
	wg.Wait()
	for _, r := range answers {
		require.Equal(t, 200, r.Status, "%s", r.Raw)
	}
	_, total := ledger(t, p, "type=bet")
	require.EqualValues(t, 1, total)
	require.EqualValues(t, signupBonus-6*credit, e2ekit.Balance(t, p), "balance")
}

// A debit beyond the balance writes nothing, so the same tx_id can be used
// again.
func TestDebitInsufficientBalance(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round, tx := roundID(), txID("d")
	resp := s.roundCall(t, "debit", s.debitBody(p, round, tx, signupBonus+credit))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InsufficientBalance", resp.Error.Code)
	_, n := ledger(t, p, "type=bet")
	require.EqualValues(t, 0, n)
	s.ok(t, "debit", s.debitBody(p, round, tx, credit))
}

// A rollback refunds a debit once, and only while the round is open.
func TestRollback(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round, d := roundID(), txID("d")
	s.ok(t, "debit", s.debitBody(p, round, d, 7*credit))
	rbTx := txID("r")
	rb := s.ok(t, "rollback", s.rollbackBody(p, round, rbTx, d))
	require.EqualValues(t, signupBonus, rb.Balance, "rollback")
	require.NotEmpty(t, rb.Entry, "rollback %+v", rb)
	list, n := ledger(t, p, "type=bet_rollback")
	require.EqualValues(t, 1, n, "rollback entries")
	require.EqualValues(t, 7*credit, list[0].Amount, "rollback entries")
	require.EqualValues(t, s.game+":"+round, list[0].RefID, "rollback entries")

	// a retry, or another rollback of the same debit, answers the first
	require.EqualValues(t, rb, s.ok(t, "rollback", s.rollbackBody(p, round, rbTx, d)), "retry")
	require.EqualValues(t, rb, s.ok(t, "rollback", s.rollbackBody(p, round, txID("r"), d)), "second rollback")
	require.EqualValues(t, signupBonus, e2ekit.Balance(t, p), "balance")

	// a debit retried after its rollback still answers the debit
	s.ok(t, "debit", s.debitBody(p, round, d, 7*credit))

	// once the round is closed, its bets stand
	d2 := txID("d")
	s.ok(t, "debit", s.debitBody(p, round, d2, 2*credit))
	s.ok(t, "credit", s.creditBody(p, round, txID("c"), 0, true))
	resp := s.roundCall(t, "rollback", s.rollbackBody(p, round, txID("r"), d2))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "RoundClosed", resp.Error.Code)
}

// A rollback that arrives before its debit refunds nothing and refuses the
// debit when it arrives.
func TestRollbackBeforeDebit(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round, d := roundID(), txID("d")
	rb := s.ok(t, "rollback", s.rollbackBody(p, round, txID("r"), d))
	require.Empty(t, rb.Entry, "rollback %+v", rb)
	require.EqualValues(t, signupBonus, rb.Balance, "rollback")
	resp := s.roundCall(t, "debit", s.debitBody(p, round, d, 5*credit))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "TransactionRolledBack", resp.Error.Code)
	require.EqualValues(t, signupBonus, e2ekit.Balance(t, p), "balance")
}

// Only debits of the same round and player can be rolled back.
func TestRollbackOnlyOwnDebits(t *testing.T) {
	s := newStage(t)
	p, q := s.player(t), s.player(t)
	round := roundID()
	d, c := txID("d"), txID("c")
	s.ok(t, "debit", s.debitBody(p, round, d, credit))
	s.ok(t, "credit", s.creditBody(p, round, c, credit, false))
	resp := s.roundCall(t, "rollback", s.rollbackBody(p, round, txID("r"), c))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	resp = s.roundCall(t, "rollback", s.rollbackBody(p, roundID(), txID("r"), d))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	resp = s.roundCall(t, "rollback", s.rollbackBody(q, round, txID("r"), d))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
}

// A round belongs to one player and is played either with settle or with
// the other calls.
func TestRoundOwnership(t *testing.T) {
	s := newStage(t)
	p, q := s.player(t), s.player(t)
	round := roundID()
	s.ok(t, "debit", s.debitBody(p, round, txID("d"), credit))
	resp := s.roundCall(t, "debit", s.debitBody(q, round, txID("d"), credit))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	resp = s.settle(t, s.settleBody(p, round, credit, 0))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)

	settledRound := roundID()
	resp = s.settle(t, s.settleBody(p, settledRound, credit, 0))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = s.roundCall(t, "debit", s.debitBody(p, settledRound, txID("d"), credit))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
}

func TestRoundTxValidation(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round := roundID()
	resp := s.roundCall(t, "debit", s.debitBody(p, round, txID("d"), 0))
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = s.roundCall(t, "debit", s.debitBody(p, round, "bad:id", credit))
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = s.roundCall(t, "credit", s.creditBody(p, round, txID("c"), -1, false))
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = s.roundCall(t, "rollback", map[string]any{"user_id": p.ID, "game_code": s.game, "round_id": round, "tx_id": txID("r")})
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
}

// A settle call and a debit whose IDs would build the same ledger key under
// one prefix ("round:{game}:tx:bet") must both be booked. The stage's fresh
// game keeps the fixed round ID "tx" free on every run.
func TestTxKeyDoesNotCollideWithSettle(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	g := s.game
	r := s.settle(t, map[string]any{"user_id": p.ID, "game_code": g, "round_id": "tx", "bet": 2 * credit, "win": 0})
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	d := s.ok(t, "debit", map[string]any{"user_id": p.ID, "game_code": g, "round_id": roundID(), "tx_id": "bet", "amount": 3 * credit})
	require.EqualValues(t, signupBonus-5*credit, d.Balance, "debit after settle: balance")
}

// A player's bet history lists their own rounds, newest first, with the net
// bet after a rollback.
func TestPlayerRounds(t *testing.T) {
	s := newStage(t)
	resp := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/rounds", nil, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	p, other := s.player(t), s.player(t)
	first, second := roundID()+"-a", roundID()+"-b"
	resp = s.settle(t, s.settleBody(p, first, 2*credit, 5*credit))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	d := txID("d")
	s.ok(t, "debit", s.debitBody(p, second, d, 3*credit))
	s.ok(t, "rollback", s.rollbackBody(p, second, txID("r"), d))
	resp = s.settle(t, s.settleBody(other, roundID()+"-c", credit, 0))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)

	r := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/rounds?size=10", nil, e2ekit.Bearer(p.Access))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var list []struct {
		RoundID string `json:"round_id"`
		Status  string `json:"status"`
		Bet     int64  `json:"bet"`
		Win     int64  `json:"win"`
	}
	r.Into(t, &list)
	require.EqualValues(t, 2, r.Page.Total, "rounds")
	require.Len(t, list, 2, "rounds")
	require.EqualValues(t, second, list[0].RoundID, "newest")
	require.EqualValues(t, 0, list[0].Bet, "newest")
	require.Equal(t, "open", list[0].Status, "newest")
	require.EqualValues(t, first, list[1].RoundID, "oldest")
	require.EqualValues(t, 2*credit, list[1].Bet, "oldest")
	require.EqualValues(t, 5*credit, list[1].Win, "oldest")
	require.Equal(t, "closed", list[1].Status, "oldest")
}
