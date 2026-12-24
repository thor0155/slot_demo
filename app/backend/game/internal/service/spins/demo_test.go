package spins

import (
	"context"
	"testing"
	"time"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/model/entity"
	"slotdemo/game/internal/protocol"
	"slotdemo/game/internal/service/demo"
	"slotdemo/game/internal/slot"
	"slotdemo/pkg/apierr"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
)

// testRedis serves the container's client as the service's RedisDB.
type testRedis struct {
	db.RedisDB
	c redis.UniversalClient
}

func (r testRedis) Client() redis.UniversalClient { return r.c }

// demoSetup adds demo wallets (starting with 1,000.00) to the fixture.
func demoSetup(t *testing.T) *fixture {
	f := setup(t)
	f.svc.demo = demo.ProvideStore(testRedis{c: f.svc.redis()})
	f.svc.demoBalance = 1000 * config.CreditCents
	return f
}

func (f *fixture) demoSpin(t *testing.T, id, reqID string, bet int64) (*protocol.SpinResult, error) {
	t.Helper()
	return f.svc.DemoSpin(context.Background(), id, protocol.SpinRequest{ReqID: reqID, GameCode: slot.CosmicCascade.Code, Bet: bet})
}

func (f *fixture) roundCount(t *testing.T) int64 {
	var n int64
	require.NoError(t, f.db.Model(&entity.Round{}).Count(&n).Error)
	return n
}

func TestDemoSpinTouchesNoWallet(t *testing.T) {
	f := demoSetup(t)
	ctx := context.Background()
	id, err := f.svc.NewDemo(ctx, time.Hour)
	require.NoError(t, err)
	rounds := f.roundCount(t)

	res, err := f.demoSpin(t, id, "demo-0001", bet)
	require.NoError(t, err)
	assert.Equal(t, int64(1000*config.CreditCents)-bet+res.TotalWin, res.Balance)
	assert.Equal(t, "demo-1", res.RoundID)
	assert.Empty(t, f.platform.ops(), "demo play calls no platform API")
	assert.Equal(t, rounds, f.roundCount(t), "and writes no round")

	// a retry answers with the spin already played
	again, err := f.demoSpin(t, id, "demo-0001", bet)
	require.NoError(t, err)
	assert.Equal(t, res.Balance, again.Balance)
	assert.Equal(t, res.Grid, again.Grid)
	balance, states, err := f.svc.DemoBalance(ctx, id, slot.CosmicCascade.Code)
	require.NoError(t, err)
	assert.Equal(t, res.Balance, balance)
	assert.Equal(t, res.Next.FreeSpinsLeft, states[0].FreeSpinsLeft)

	next, err := f.demoSpin(t, id, "demo-0002", bet)
	if err == nil { // free spins (from the first spin) may need no bet
		assert.Equal(t, "demo-2", next.RoundID)
	}
	// only the last answer is kept, in the wallet: spins leave no keys behind
	keys, err := f.svc.redis().Keys(ctx, "game:demo:"+id+"*").Result()
	require.NoError(t, err)
	assert.Equal(t, []string{"game:demo:" + id}, keys)
}

func TestDemoSpinRefusals(t *testing.T) {
	f := demoSetup(t)
	ctx := context.Background()
	id, err := f.svc.demo.Create(ctx, bet-1, time.Hour)
	require.NoError(t, err)

	_, err = f.demoSpin(t, id, "demo-0001", bet)
	assert.Equal(t, apierr.CodeInsufficientBalance, errorx.GetCode(err))
	_, err = f.demoSpin(t, id, "demo-0002", 3*config.CreditCents)
	assert.Equal(t, errorx.ErrorCodeInvalidRequest, errorx.GetCode(err), "a bet the settings do not offer")
	_, err = f.demoSpin(t, "no-such-wallet", "demo-0003", bet)
	assert.Equal(t, errorx.ErrorCodeInvalidToken, errorx.GetCode(err), "a wallet gone with its session")
}

func TestDemoRefill(t *testing.T) {
	f := demoSetup(t)
	ctx := context.Background()
	id, err := f.svc.NewDemo(ctx, time.Hour)
	require.NoError(t, err)
	_, err = f.svc.DemoRefill(ctx, id)
	assert.ErrorIs(t, err, DemoCreditsLeftError, "credits left: no refill")

	low, err := f.svc.demo.Create(ctx, config.CreditCents-1, time.Hour) // below the smallest bet, 1.00
	require.NoError(t, err)
	balance, err := f.svc.DemoRefill(ctx, low)
	require.NoError(t, err)
	assert.Equal(t, int64(1000*config.CreditCents), balance)
	got, _, err := f.svc.DemoBalance(ctx, low, slot.CosmicCascade.Code)
	require.NoError(t, err)
	assert.Equal(t, balance, got)
	assert.Empty(t, f.platform.ops())
}
