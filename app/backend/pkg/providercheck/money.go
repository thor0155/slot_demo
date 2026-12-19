package providercheck

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

// moneyAnswer is the answer of a debit, credit or rollback.
type moneyAnswer struct {
	TxID    string `json:"tx_id"`
	Balance int64  `json:"balance"`
	EntryID string `json:"entry_id"`
}

// stake is what the walkthrough bets and wins: one credit, in cents.
const stake = 100

// money walks through the money calls with a test launch token.
func (c *checker) money(ctx context.Context) {
	steps := []string{"redeem", "redeem again", "wallet", "debit", "debit retried", "credit",
		"rollback first", "debit after its rollback", "close after the rollback", "settle", "settle retried"}
	if c.cfg.Game == "" || c.cfg.LaunchToken == "" {
		for _, s := range steps {
			c.add("money: "+s, Skip, "needs a game and a test launch token (platformctl game test-launch)")
		}
		return
	}
	w := &walk{c: c, ctx: ctx, steps: steps}
	w.run()
	for _, s := range w.steps[w.done:] {
		c.add("money: "+s, Skip, "an earlier step failed")
	}
}

type walk struct {
	c     *checker
	ctx   context.Context
	steps []string
	done  int
}

// step records the next step; it reports whether the walk goes on.
func (w *walk) step(err error, detail string, args ...any) bool {
	name := "money: " + w.steps[w.done]
	w.done++
	if err != nil {
		w.c.add(name, Fail, "%v", err)
		return false
	}
	w.c.add(name, Pass, detail, args...)
	return true
}

// expect calls and checks the status (and error code, for a refusal).
func (w *walk) expect(method, path string, body any, status int, code string, out any) error {
	a, err := w.c.call(w.ctx, method, path, body)
	if err != nil {
		return err
	}
	if a.Status != status || a.Code != code {
		return fmt.Errorf("%s %s answered %d %s, want %d %s: %s", method, path, a.Status, a.Code, status, code, a.Raw)
	}
	if out != nil {
		return json.Unmarshal(a.Data, out)
	}
	return nil
}

func (w *walk) run() {
	var ticket struct {
		UserID   string `json:"user_id"`
		GameCode string `json:"game_code"`
	}
	err := w.expect(http.MethodPost, "/launch/redeem", map[string]any{"token": w.c.cfg.LaunchToken}, http.StatusOK, "", &ticket)
	if err == nil && ticket.GameCode != w.c.cfg.Game {
		err = fmt.Errorf("the token is for game %s, not %s", ticket.GameCode, w.c.cfg.Game)
	}
	if !w.step(err, "player %s, game %s", ticket.UserID, ticket.GameCode) {
		return
	}
	err = w.expect(http.MethodPost, "/launch/redeem", map[string]any{"token": w.c.cfg.LaunchToken}, http.StatusUnauthorized, "InvalidToken", nil)
	if !w.step(err, "refused: a launch token works once") {
		return
	}
	var wallet struct {
		Balance int64 `json:"balance"`
	}
	err = w.expect(http.MethodGet, "/wallets/"+ticket.UserID, nil, http.StatusOK, "", &wallet)
	if err == nil && wallet.Balance < stake {
		err = fmt.Errorf("the test player has %d cents; the walkthrough bets %d", wallet.Balance, stake)
	}
	if !w.step(err, "balance %d", wallet.Balance) {
		return
	}
	start := wallet.Balance

	id := "conf-" + strconv.FormatInt(w.c.cfg.Now().UnixNano(), 36)
	tx := func(round, txID string, extra map[string]any) map[string]any {
		m := map[string]any{"user_id": ticket.UserID, "game_code": w.c.cfg.Game, "round_id": id + round, "tx_id": id + txID}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	debit := tx("-r1", "-d1", map[string]any{"amount": stake})
	var first, again moneyAnswer
	err = w.expect(http.MethodPost, "/rounds/debit", debit, http.StatusOK, "", &first)
	if err == nil && first.Balance != start-stake {
		err = fmt.Errorf("balance %d after the debit, want %d", first.Balance, start-stake)
	}
	if !w.step(err, "balance %d, entry %s", first.Balance, first.EntryID) {
		return
	}
	err = w.expect(http.MethodPost, "/rounds/debit", debit, http.StatusOK, "", &again)
	if err == nil && again != first {
		err = fmt.Errorf("the retry answered %+v, the first call %+v: a retry must get the same answer", again, first)
	}
	if !w.step(err, "the same answer, no second entry") {
		return
	}
	var credit moneyAnswer
	err = w.expect(http.MethodPost, "/rounds/credit", tx("-r1", "-c1", map[string]any{"amount": stake, "final": true}), http.StatusOK, "", &credit)
	if err == nil && credit.Balance != start {
		err = fmt.Errorf("balance %d after the credit, want %d", credit.Balance, start)
	}
	if !w.step(err, "balance %d, round closed", credit.Balance) {
		return
	}
	// a rollback that arrives before its debit (the debit timed out) is
	// recorded, moves no money, and the debit is then refused
	var rb moneyAnswer
	err = w.expect(http.MethodPost, "/rounds/rollback", tx("-r2", "-b2", map[string]any{"ref_tx_id": id + "-d2"}), http.StatusOK, "", &rb)
	if err == nil && (rb.EntryID != "" || rb.Balance != start) {
		err = fmt.Errorf("a rollback of a debit never made answered %+v: it moves no money", rb)
	}
	if !w.step(err, "recorded, no money moved") {
		return
	}
	err = w.expect(http.MethodPost, "/rounds/debit", tx("-r2", "-d2", map[string]any{"amount": stake}), http.StatusConflict, "TransactionRolledBack", nil)
	if !w.step(err, "refused: TransactionRolledBack") {
		return
	}
	// the round stays open until a final credit, here of nothing
	var closed moneyAnswer
	err = w.expect(http.MethodPost, "/rounds/credit", tx("-r2", "-c2", map[string]any{"amount": 0, "final": true}), http.StatusOK, "", &closed)
	if err == nil && closed.Balance != start {
		err = fmt.Errorf("balance %d after closing, want %d", closed.Balance, start)
	}
	if !w.step(err, "a final credit of 0 closes the round") {
		return
	}
	settle := map[string]any{"user_id": ticket.UserID, "game_code": w.c.cfg.Game, "round_id": id + "-r3", "bet": stake, "win": stake}
	var s1, s2 json.RawMessage
	err = w.expect(http.MethodPost, "/rounds/settle", settle, http.StatusOK, "", &s1)
	if !w.step(err, "%s", s1) {
		return
	}
	err = w.expect(http.MethodPost, "/rounds/settle", settle, http.StatusOK, "", &s2)
	if err == nil && string(s1) != string(s2) {
		err = fmt.Errorf("the retry answered %s, the first call %s", s2, s1)
	}
	w.step(err, "the same answer")
}
