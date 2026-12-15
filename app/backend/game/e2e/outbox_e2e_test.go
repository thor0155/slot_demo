//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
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
	require.NoError(t, err)
	defer nc.Close()
	rounds := make(chan *nats.Msg, 16)
	_, err = nc.ChanSubscribe("game.round.settled", rounds)
	require.NoError(t, err)
	require.NoError(t, nc.Flush())

	p := e2ekit.NewPlayer(t, "game")
	w, _ := login(t, p)
	res := decode[spinResult](t, w.spin(reqID(), credit))

	// wallet events are platform's (platform.wallet.changed)
	deadline := time.After(10 * time.Second)
	var gotRound bool
	for !gotRound {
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
				require.EqualValues(t, p.ID, ev.UserID, "round event: %s", m.Data)
				require.EqualValues(t, credit, ev.Bet, "round event: %s", m.Data)
				require.EqualValues(t, res.TotalWin, ev.Win, "round event: %s", m.Data)
				gotRound = true
			}
		case <-deadline:
			t.Fatalf("round event missing")
		}
	}
}
