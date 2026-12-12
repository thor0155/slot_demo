//go:build e2e

package e2e

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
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
	e2ekit.Expect(t, r, 200, "")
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
	if d.Balance != signupBonus-5*credit || d.Entry == "" {
		t.Fatalf("debit %+v", d)
	}
	c1 := s.ok(t, "credit", s.creditBody(p, round, txID("c"), 12*credit, false))
	c2 := s.ok(t, "credit", s.creditBody(p, round, txID("c"), 3*credit, true))
	want := int64(signupBonus - 5*credit + 15*credit)
	if c1.Balance != want-3*credit || c2.Balance != want || c2.Entry == "" {
		t.Fatalf("credits %+v %+v", c1, c2)
	}
	if b := e2ekit.Balance(t, p); b != want {
		t.Fatalf("balance %d, want %d", b, want)
	}
	list, _ := ledger(t, p, "")
	if list[0].Type != "payout" || list[2].Type != "bet" || list[2].RefID != s.game+":"+round || list[2].ID != d.Entry {
		t.Fatalf("ledger %+v", list)
	}

	// the round is closed
	e2ekit.Expect(t, s.roundCall(t, "debit", s.debitBody(p, round, txID("d"), credit)), 409, "RoundClosed")
	e2ekit.Expect(t, s.roundCall(t, "credit", s.creditBody(p, round, txID("c"), credit, true)), 409, "RoundClosed")
}

// A losing round closes with a zero credit, which writes no ledger entry.
func TestCreditZero(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round := roundID()
	s.ok(t, "debit", s.debitBody(p, round, txID("d"), 2*credit))
	c := s.ok(t, "credit", s.creditBody(p, round, txID("c"), 0, true))
	if c.Entry != "" || c.Balance != signupBonus-2*credit {
		t.Fatalf("zero credit %+v", c)
	}
	if _, n := ledger(t, p, "type=payout"); n != 0 {
		t.Fatalf("%d payout entries", n)
	}
}

// A credit opens a round that has no debit (a free round).
func TestCreditOpensRound(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	c := s.ok(t, "credit", s.creditBody(p, roundID(), txID("c"), 8*credit, true))
	if c.Balance != signupBonus+8*credit {
		t.Fatalf("credit %+v", c)
	}
}

// A retry answers the first call, even after the balance moved on; the same
// tx_id with other values is a conflict.
func TestRoundTxIdempotent(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round, tx := roundID(), txID("d")
	first := s.ok(t, "debit", s.debitBody(p, round, tx, 4*credit))
	s.ok(t, "debit", s.debitBody(p, round, txID("d"), credit)) // the balance moves on
	if again := s.ok(t, "debit", s.debitBody(p, round, tx, 4*credit)); again != first {
		t.Fatalf("retry %+v, first %+v", again, first)
	}
	if b := e2ekit.Balance(t, p); b != signupBonus-5*credit {
		t.Fatalf("balance %d: the retry moved money", b)
	}
	e2ekit.Expect(t, s.roundCall(t, "debit", s.debitBody(p, round, tx, 3*credit)), 409, "Conflict")
	e2ekit.Expect(t, s.roundCall(t, "credit", s.creditBody(p, round, tx, 4*credit, false)), 409, "Conflict")
	e2ekit.Expect(t, s.roundCall(t, "debit", s.debitBody(p, roundID(), tx, 4*credit)), 409, "Conflict")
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
		e2ekit.Expect(t, r, 200, "")
	}
	if _, total := ledger(t, p, "type=bet"); total != 1 {
		t.Fatalf("%d bet entries", total)
	}
	if b := e2ekit.Balance(t, p); b != signupBonus-6*credit {
		t.Fatalf("balance %d", b)
	}
}

// A debit beyond the balance writes nothing, so the same tx_id can be used
// again.
func TestDebitInsufficientBalance(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round, tx := roundID(), txID("d")
	e2ekit.Expect(t, s.roundCall(t, "debit", s.debitBody(p, round, tx, signupBonus+credit)), 409, "InsufficientBalance")
	if _, n := ledger(t, p, "type=bet"); n != 0 {
		t.Fatalf("%d bet entries", n)
	}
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
	if rb.Balance != signupBonus || rb.Entry == "" {
		t.Fatalf("rollback %+v", rb)
	}
	list, n := ledger(t, p, "type=bet_rollback")
	if n != 1 || list[0].Amount != 7*credit || list[0].RefID != s.game+":"+round {
		t.Fatalf("rollback entries %d %+v", n, list)
	}

	// a retry, or another rollback of the same debit, answers the first
	if again := s.ok(t, "rollback", s.rollbackBody(p, round, rbTx, d)); again != rb {
		t.Fatalf("retry %+v, first %+v", again, rb)
	}
	if other := s.ok(t, "rollback", s.rollbackBody(p, round, txID("r"), d)); other != rb {
		t.Fatalf("second rollback %+v, first %+v", other, rb)
	}
	if b := e2ekit.Balance(t, p); b != signupBonus {
		t.Fatalf("balance %d: refunded twice", b)
	}

	// a debit retried after its rollback still answers the debit
	s.ok(t, "debit", s.debitBody(p, round, d, 7*credit))

	// once the round is closed, its bets stand
	d2 := txID("d")
	s.ok(t, "debit", s.debitBody(p, round, d2, 2*credit))
	s.ok(t, "credit", s.creditBody(p, round, txID("c"), 0, true))
	e2ekit.Expect(t, s.roundCall(t, "rollback", s.rollbackBody(p, round, txID("r"), d2)), 409, "RoundClosed")
}

// A rollback that arrives before its debit refunds nothing and refuses the
// debit when it arrives.
func TestRollbackBeforeDebit(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round, d := roundID(), txID("d")
	rb := s.ok(t, "rollback", s.rollbackBody(p, round, txID("r"), d))
	if rb.Entry != "" || rb.Balance != signupBonus {
		t.Fatalf("rollback %+v", rb)
	}
	e2ekit.Expect(t, s.roundCall(t, "debit", s.debitBody(p, round, d, 5*credit)), 409, "TransactionRolledBack")
	if b := e2ekit.Balance(t, p); b != signupBonus {
		t.Fatalf("balance %d: the late debit was taken", b)
	}
}

// Only debits of the same round and player can be rolled back.
func TestRollbackOnlyOwnDebits(t *testing.T) {
	s := newStage(t)
	p, q := s.player(t), s.player(t)
	round := roundID()
	d, c := txID("d"), txID("c")
	s.ok(t, "debit", s.debitBody(p, round, d, credit))
	s.ok(t, "credit", s.creditBody(p, round, c, credit, false))
	e2ekit.Expect(t, s.roundCall(t, "rollback", s.rollbackBody(p, round, txID("r"), c)), 409, "Conflict")
	e2ekit.Expect(t, s.roundCall(t, "rollback", s.rollbackBody(p, roundID(), txID("r"), d)), 409, "Conflict")
	e2ekit.Expect(t, s.roundCall(t, "rollback", s.rollbackBody(q, round, txID("r"), d)), 409, "Conflict")
}

// A round belongs to one player and is played either with settle or with
// the other calls.
func TestRoundOwnership(t *testing.T) {
	s := newStage(t)
	p, q := s.player(t), s.player(t)
	round := roundID()
	s.ok(t, "debit", s.debitBody(p, round, txID("d"), credit))
	e2ekit.Expect(t, s.roundCall(t, "debit", s.debitBody(q, round, txID("d"), credit)), 409, "Conflict")
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, round, credit, 0)), 409, "Conflict")

	settledRound := roundID()
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, settledRound, credit, 0)), 200, "")
	e2ekit.Expect(t, s.roundCall(t, "debit", s.debitBody(p, settledRound, txID("d"), credit)), 409, "Conflict")
}

func TestRoundTxValidation(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	round := roundID()
	e2ekit.Expect(t, s.roundCall(t, "debit", s.debitBody(p, round, txID("d"), 0)), 400, "InvalidRequest")
	e2ekit.Expect(t, s.roundCall(t, "debit", s.debitBody(p, round, "bad:id", credit)), 400, "InvalidRequest")
	e2ekit.Expect(t, s.roundCall(t, "credit", s.creditBody(p, round, txID("c"), -1, false)), 400, "InvalidRequest")
	e2ekit.Expect(t, s.roundCall(t, "rollback", map[string]any{"user_id": p.ID, "game_code": s.game, "round_id": round, "tx_id": txID("r")}), 400, "InvalidRequest")
}

// A settle call and a debit whose IDs would build the same ledger key under
// one prefix ("round:{game}:tx:bet") must both be booked. The stage's fresh
// game keeps the fixed round ID "tx" free on every run.
func TestTxKeyDoesNotCollideWithSettle(t *testing.T) {
	s := newStage(t)
	p := s.player(t)
	g := s.game
	r := s.settle(t, map[string]any{"user_id": p.ID, "game_code": g, "round_id": "tx", "bet": 2 * credit, "win": 0})
	e2ekit.Expect(t, r, 200, "")
	d := s.ok(t, "debit", map[string]any{"user_id": p.ID, "game_code": g, "round_id": roundID(), "tx_id": "bet", "amount": 3 * credit})
	if d.Balance != signupBonus-5*credit {
		t.Fatalf("debit after settle: balance %d, want %d", d.Balance, signupBonus-5*credit)
	}
}

// A player's bet history lists their own rounds, newest first, with the net
// bet after a rollback.
func TestPlayerRounds(t *testing.T) {
	s := newStage(t)
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/rounds", nil, nil), 401, "")
	p, other := s.player(t), s.player(t)
	first, second := roundID()+"-a", roundID()+"-b"
	e2ekit.Expect(t, s.settle(t, s.settleBody(p, first, 2*credit, 5*credit)), 200, "")
	d := txID("d")
	s.ok(t, "debit", s.debitBody(p, second, d, 3*credit))
	s.ok(t, "rollback", s.rollbackBody(p, second, txID("r"), d))
	e2ekit.Expect(t, s.settle(t, s.settleBody(other, roundID()+"-c", credit, 0)), 200, "")

	r := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/rounds?size=10", nil, e2ekit.Bearer(p.Access))
	e2ekit.Expect(t, r, 200, "")
	var list []struct {
		RoundID string `json:"round_id"`
		Status  string `json:"status"`
		Bet     int64  `json:"bet"`
		Win     int64  `json:"win"`
	}
	r.Into(t, &list)
	if r.Page.Total != 2 || len(list) != 2 {
		t.Fatalf("rounds %d %+v", r.Page.Total, list)
	}
	if list[0].RoundID != second || list[0].Bet != 0 || list[0].Status != "open" {
		t.Fatalf("newest %+v", list[0])
	}
	if list[1].RoundID != first || list[1].Bet != 2*credit || list[1].Win != 5*credit || list[1].Status != "closed" {
		t.Fatalf("oldest %+v", list[1])
	}
}
