//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

// TestOutboxPublishesEvents needs NATS, which the stack does not expose:
//
//	task docker:forward
//	NATS_URL=nats://127.0.0.1:14222 task game:e2e
func TestOutboxPublishesEvents(t *testing.T) {
	natsURL := os.Getenv("NATS_URL")
	if natsURL == "" {
		t.Skip("NATS_URL not set (run task docker:forward)")
	}
	nc, err := nats.Connect(natsURL)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	rounds := make(chan *nats.Msg, 16)
	wallets := make(chan *nats.Msg, 16)
	if _, err := nc.ChanSubscribe("game.round.settled", rounds); err != nil {
		t.Fatal(err)
	}
	if _, err := nc.ChanSubscribe("game.wallet.changed", wallets); err != nil {
		t.Fatal(err)
	}
	if err := nc.Flush(); err != nil {
		t.Fatal(err)
	}

	p := newPlayer(t)
	w, _ := login(t, p) // creates the wallet: signup_bonus entry
	res := decode[spinResult](t, w.spin(reqID(), credit))

	deadline := time.After(10 * time.Second)
	var gotRound bool
	ledger := map[string]bool{}
	for !gotRound || !ledger["signup_bonus"] || !ledger["bet"] {
		select {
		case m := <-rounds:
			var ev struct {
				RoundID string `json:"round_id"`
				UserID  string `json:"user_id"`
				Bet     int64  `json:"bet"`
				Win     int64  `json:"win"`
			}
			_ = json.Unmarshal(m.Data, &ev)
			if ev.RoundID == res.RoundID {
				if ev.UserID != p.ID || ev.Bet != credit || ev.Win != res.TotalWin {
					t.Fatalf("round event: %s", m.Data)
				}
				gotRound = true
			}
		case m := <-wallets:
			var ev struct {
				UserID string `json:"user_id"`
				Type   string `json:"type"`
			}
			_ = json.Unmarshal(m.Data, &ev)
			if ev.UserID == p.ID {
				ledger[ev.Type] = true
			}
		case <-deadline:
			t.Fatalf("events missing: round=%v ledger=%v", gotRound, ledger)
		}
	}
}
