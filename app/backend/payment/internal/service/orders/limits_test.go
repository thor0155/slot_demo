package orders

import (
	"context"
	"sync"
	"testing"
	"time"

	"slotdemo/payment/internal/model"
	"slotdemo/payment/internal/model/entity"
	"slotdemo/pkg/apierr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/errorx"
)

// The platform's limits in newFixture: daily 1000, weekly 3000, monthly 6000.

func i64(v int64) *int64 { return &v }

func limit(t *testing.T, v *model.LimitsView, period string) model.LimitView {
	t.Helper()
	for _, l := range v.Limits {
		if l.Period == period {
			return l
		}
	}
	t.Fatalf("no %s limit", period)
	return model.LimitView{}
}

// Orders count toward a limit while pending, paid or credited, in a rolling
// window; failed and expired ones do not.
func TestDepositLimitRefusesOrders(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for range 2 {
		_, err := f.s.Create(ctx, 42, "pack_500") // pending: counts
		require.NoError(t, err)
	}
	_, err := f.s.Create(ctx, 42, "pack_100")
	assert.Equal(t, apierr.CodeDepositLimitExceeded, errorx.GetCode(err))

	v, err := f.s.Limits(ctx, 42)
	require.NoError(t, err)
	assert.Equal(t, model.LimitView{Period: "daily", PlatformLimit: 1000, Limit: 1000, Used: 1000, Remaining: 0}, limit(t, v, "daily"))
	assert.Equal(t, int64(2000), limit(t, v, "weekly").Remaining)

	// an expired order frees its room
	require.NoError(t, f.gdb().Model(&entity.PaymentOrder{}).Where("user_id = 42").Limit(1).
		Update("status", entity.OrderExpired).Error)
	_, err = f.s.Create(ctx, 42, "pack_100")
	require.NoError(t, err)

	// another player has room of their own; a day later, so does this one
	_, err = f.s.Create(ctx, 43, "pack_500")
	require.NoError(t, err)
	f.clock = f.clock.Add(24*time.Hour + time.Second)
	_, err = f.s.Create(ctx, 42, "pack_500")
	require.NoError(t, err)
}

// A stricter limit applies at once; a looser one (or none) waits a day, and
// setting the current values again drops the wait.
func TestOwnDepositLimits(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	v, err := f.s.SetLimits(ctx, 42, LimitsInput{"daily": i64(200)})
	require.NoError(t, err)
	assert.Equal(t, int64(200), limit(t, v, "daily").Limit)
	assert.Nil(t, limit(t, v, "daily").Pending)
	_, err = f.s.Create(ctx, 42, "pack_500")
	assert.Equal(t, apierr.CodeDepositLimitExceeded, errorx.GetCode(err))

	v, err = f.s.SetLimits(ctx, 42, LimitsInput{"daily": i64(800)})
	require.NoError(t, err)
	d := limit(t, v, "daily")
	assert.Equal(t, int64(200), d.Limit, "a looser limit waits")
	require.NotNil(t, d.Pending)
	assert.Equal(t, int64(800), *d.Pending.OwnLimit)
	assert.True(t, f.clock.Add(24*time.Hour).Equal(d.Pending.EffectiveAt))

	// still waiting a moment before; applied at the time
	f.clock = f.clock.Add(24*time.Hour - time.Second)
	v, _ = f.s.Limits(ctx, 42)
	assert.Equal(t, int64(200), limit(t, v, "daily").Limit)
	f.clock = f.clock.Add(time.Second)
	v, _ = f.s.Limits(ctx, 42)
	assert.Equal(t, int64(800), limit(t, v, "daily").Limit)
	assert.Nil(t, limit(t, v, "daily").Pending)

	// none is looser too; asking for the current value again cancels it
	v, _ = f.s.SetLimits(ctx, 42, LimitsInput{})
	assert.NotNil(t, limit(t, v, "daily").Pending)
	v, _ = f.s.SetLimits(ctx, 42, LimitsInput{"daily": i64(800)})
	assert.Nil(t, limit(t, v, "daily").Pending)
	assert.Equal(t, int64(800), *limit(t, v, "daily").OwnLimit)
}

func TestOwnDepositLimitValidation(t *testing.T) {
	f := newFixture(t)
	for _, in := range []LimitsInput{{"daily": i64(0)}, {"daily": i64(-5)}, {"weekly": i64(3001)}} {
		_, err := f.s.SetLimits(context.Background(), 42, in)
		assert.Equal(t, errorx.ErrorCodeInvalidRequest, errorx.GetCode(err), "%v", in)
	}
}

// Orders placed at once cannot both fit the same room: the limits row lock
// orders them.
func TestDepositLimitConcurrentOrders(t *testing.T) {
	f := newFixture(t)
	f.s.now = time.Now // real time: the goroutines run together
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.s.Create(context.Background(), 42, "pack_500"); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	assert.Equal(t, 2, ok, "daily limit 1000 fits two orders of 500")
}
