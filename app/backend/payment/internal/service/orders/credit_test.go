package orders

// Crediting state machine against a real MySQL (go-framework testenv): the row
// locks, SKIP LOCKED claims and "status = paid" guards are SQL, so a fake
// DAO would not test them. Skipped with -short or without Docker.

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	v202612100000 "slotdemo/payment/cmd/migrate/migration/v202612100000"
	v202612200000 "slotdemo/payment/cmd/migrate/migration/v202612200000"
	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/dao/limitd"
	"slotdemo/payment/internal/dao/orderd"
	"slotdemo/payment/internal/model/entity"
	"slotdemo/pkg/apierr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/testenv"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var mysqlEnv = testenv.MySQL{Init: func(g *gorm.DB) error {
	if err := v202612100000.GormMigration.Migrate(g); err != nil {
		return err
	}
	return v202612200000.GormMigration.Migrate(g)
}}

// fakeProvider is the provider's side: trades holds what it recorded per
// order (none: it has no payment for the order); err makes queries fail.
type fakeProvider struct {
	mu     sync.Mutex
	trades map[uint64]*Trade
	err    error
}

func (p *fakeProvider) Name() string    { return MockName }
func (p *fakeProvider) AckBody() string { return "1|OK" }
func (p *fakeProvider) Statement(context.Context, time.Time, time.Time) ([]StatementLine, error) {
	return nil, errors.New("unused")
}
func (p *fakeProvider) CreatePayment(_ context.Context, o *entity.PaymentOrder) (string, error) {
	return "https://pay.test/" + strconv.FormatUint(o.ID, 10), nil
}
func (p *fakeProvider) ParseNotify(*http.Request) (*Notify, error) { return nil, errors.New("unused") }
func (p *fakeProvider) Query(_ context.Context, o *entity.PaymentOrder) (*Trade, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return nil, p.err
	}
	if t, ok := p.trades[o.ID]; ok {
		return t, nil
	}
	return &Trade{Status: TradeNone}, nil
}

func (p *fakeProvider) record(id uint64, t *Trade) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.trades[id] = t
}

func TestMain(m *testing.M) {
	code := m.Run()
	mysqlEnv.Stop()
	os.Exit(code)
}

// testDB serves the container's connection as the service's MysqlDB.
type testDB struct {
	db.MysqlDB
	g *gorm.DB
}

func (d testDB) Session() *gorm.DB { return d.g.Session(&gorm.Session{NewDB: true}) }

type depositCall struct {
	UserID  uint64
	OrderID string
	Credits int64
	Remark  string
	Err     error
}

// fakeWallets stands in for platform: err is what Deposit returns, hook runs
// inside Deposit (while the order is being credited).
type fakeWallets struct {
	mu    sync.Mutex
	err   error
	hook  func()
	calls []depositCall
}

func (w *fakeWallets) Deposit(_ context.Context, userID uint64, orderID string, credits int64, remark string) error {
	w.mu.Lock()
	hook, err := w.hook, w.err
	w.mu.Unlock()
	if hook != nil {
		hook()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, depositCall{userID, orderID, credits, remark, err})
	return err
}

func (w *fakeWallets) set(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.err = err
}

func (w *fakeWallets) succeeded() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, c := range w.calls {
		if c.Err == nil {
			n++
		}
	}
	return n
}

func (w *fakeWallets) total() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.calls)
}

type fixture struct {
	t        *testing.T
	db       *gorm.DB
	s        *Service
	dao      orderd.OrderDao
	wallets  *fakeWallets
	provider *fakeProvider
	clock    time.Time
}

var errPlatformDown = errors.New("platform unreachable")

func newFixture(t *testing.T) *fixture {
	t.Helper()
	g := mysqlEnv.DB(t)
	require.NoError(t, g.Exec("TRUNCATE TABLE payment_orders").Error)
	require.NoError(t, g.Exec("TRUNCATE TABLE deposit_limits").Error)
	f := &fixture{t: t, db: g, dao: orderd.NewOrderDao(), wallets: &fakeWallets{},
		provider: &fakeProvider{trades: map[uint64]*Trade{}},
		clock:    time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)}
	cfg := &config.Config{CreditTimeout: 5 * time.Second, QueryTimeout: 5 * time.Second, OrderTTL: 30 * time.Minute,
		DepositLimits: config.Limits{Daily: 1000, Weekly: 3000, Monthly: 6000}, LimitIncreaseDelay: 24 * time.Hour,
		Packs: []config.Pack{{Code: "pack_100", Price: 100, Credits: 1000}, {Code: "pack_500", Price: 500, Credits: 5500}}}
	f.s = NewService(cfg, testDB{g: g}, f.dao, limitd.NewLimitDao(), f.provider, f.wallets, zap.NewNop())
	f.s.now = func() time.Time { return f.clock }
	return f
}

func (f *fixture) gdb() *gorm.DB { return f.db.Session(&gorm.Session{NewDB: true}) }

// order inserts an order with the given status (credits 100000, amount 100).
func (f *fixture) order(status string) *entity.PaymentOrder {
	f.t.Helper()
	o := &entity.PaymentOrder{UserID: 42, PackCode: "pack_100", Amount: 100, Credits: 100000, Status: status,
		Provider: MockName, CreatedAt: f.clock, UpdatedAt: f.clock}
	if status == entity.OrderPaid {
		o.PaidAt = &f.clock
	}
	require.NoError(f.t, f.dao.Create(f.gdb(), o))
	return o
}

func (f *fixture) reload(id uint64) *entity.PaymentOrder {
	f.t.Helper()
	o, err := f.dao.FindByID(f.gdb(), id)
	require.NoError(f.t, err)
	require.NotNil(f.t, o)
	return o
}

// notify is the provider recording the payment (or failure) and sending its
// callback.
func (f *fixture) notify(o *entity.PaymentOrder, success bool) error {
	status := TradeFailed
	if success {
		status = TradePaid
	}
	f.provider.record(o.ID, &Trade{Status: status, Amount: o.Amount, TradeNo: "T1"})
	return f.s.HandleNotify(context.Background(), &Notify{OrderID: o.ID, Amount: o.Amount, Success: success, TradeNo: "T1"})
}

func TestLeaseOutlastsOneCall(t *testing.T) {
	s := &Service{cfg: &config.Config{CreditTimeout: 5 * time.Second}}
	assert.Greater(t, s.lease(), s.cfg.CreditTimeout)
}

func TestNotifyCreditsOnce(t *testing.T) {
	f := newFixture(t)
	o := f.order(entity.OrderPending)

	require.NoError(t, f.notify(o, true))
	got := f.reload(o.ID)
	assert.Equal(t, entity.OrderCredited, got.Status)
	assert.Equal(t, "T1", got.ProviderTradeNo)
	require.NotNil(t, got.PaidAt)
	assert.WithinDuration(t, f.clock, *got.PaidAt, 0)
	require.NotNil(t, got.CreditedAt)
	assert.WithinDuration(t, f.clock, *got.CreditedAt, 0)
	assert.Nil(t, got.NextCreditAt)
	assert.Equal(t, 0, got.CreditAttempts)
	require.Len(t, f.wallets.calls, 1)
	assert.Equal(t, depositCall{UserID: 42, OrderID: strconv.FormatUint(o.ID, 10), Credits: 100000, Remark: "pack_100"}, f.wallets.calls[0])

	// the provider retries its callback: acknowledged, platform not called again
	require.NoError(t, f.notify(o, true))
	assert.Equal(t, 1, f.wallets.total())
}

func TestCreditFailureSchedulesRetry(t *testing.T) {
	f := newFixture(t)
	o := f.order(entity.OrderPending)
	f.wallets.set(errPlatformDown)

	// the callback is acknowledged although platform is down
	require.NoError(t, f.notify(o, true))
	got := f.reload(o.ID)
	assert.Equal(t, entity.OrderPaid, got.Status)
	assert.Equal(t, 1, got.CreditAttempts)
	require.NotNil(t, got.NextCreditAt)
	assert.WithinDuration(t, f.clock.Add(Backoff(1)), *got.NextCreditAt, 0)
	assert.Equal(t, errPlatformDown.Error(), got.CreditError)

	// not due yet: the worker leaves it alone
	f.clock = f.clock.Add(Backoff(1) - time.Millisecond)
	f.s.CreditDue(context.Background())
	assert.Equal(t, 1, f.wallets.total())

	// due, platform still down: second attempt, longer wait
	f.clock = f.clock.Add(time.Millisecond)
	f.s.CreditDue(context.Background())
	got = f.reload(o.ID)
	assert.Equal(t, entity.OrderPaid, got.Status)
	assert.Equal(t, 2, got.CreditAttempts)
	require.NotNil(t, got.NextCreditAt)
	assert.WithinDuration(t, f.clock.Add(Backoff(2)), *got.NextCreditAt, 0)

	// platform is back: credited, exactly one successful deposit
	f.wallets.set(nil)
	f.clock = f.clock.Add(Backoff(2))
	f.s.CreditDue(context.Background())
	got = f.reload(o.ID)
	assert.Equal(t, entity.OrderCredited, got.Status)
	require.NotNil(t, got.CreditedAt)
	assert.WithinDuration(t, f.clock, *got.CreditedAt, 0)
	assert.Nil(t, got.NextCreditAt)
	assert.Empty(t, got.CreditError)
	assert.Equal(t, 2, got.CreditAttempts) // history kept
	assert.Equal(t, 3, f.wallets.total())
	assert.Equal(t, 1, f.wallets.succeeded())

	// nothing left for the worker
	f.clock = f.clock.Add(time.Hour)
	f.s.CreditDue(context.Background())
	assert.Equal(t, 3, f.wallets.total())
}

func TestCreditErrorTruncated(t *testing.T) {
	f := newFixture(t)
	o := f.order(entity.OrderPending)
	long := ""
	for len(long) < 300 {
		long += "錯誤" // multi-byte: the cut must stay valid UTF-8
	}
	f.wallets.set(errors.New(long))
	require.NoError(t, f.notify(o, true))
	got := f.reload(o.ID)
	assert.LessOrEqual(t, len(got.CreditError), 255)
	assert.NotEmpty(t, got.CreditError)
}

func TestSettledOrdersAreNotCredited(t *testing.T) {
	for _, status := range []string{entity.OrderFailed, entity.OrderCredited, entity.OrderPaid} {
		t.Run(status, func(t *testing.T) {
			f := newFixture(t)
			o := f.order(status)
			require.NoError(t, f.notify(o, true))
			assert.Equal(t, status, f.reload(o.ID).Status)
			assert.Zero(t, f.wallets.total(), "a callback must not credit a %s order", status)
		})
	}
}

// A payment the provider confirms for an order that has already expired (the
// player paid just as it expired) is still credited: the money was taken.
// Anything else leaves the expired order alone.
func TestLatePaymentIsCredited(t *testing.T) {
	f := newFixture(t)
	failed := f.order(entity.OrderExpired)
	require.NoError(t, f.notify(failed, false))
	assert.Equal(t, entity.OrderExpired, f.reload(failed.ID).Status)

	forged := f.order(entity.OrderExpired)
	err := f.s.HandleNotify(context.Background(), &Notify{OrderID: forged.ID, Amount: 100, Success: true, TradeNo: "X"})
	assert.ErrorIs(t, err, NotConfirmedError)
	assert.Equal(t, entity.OrderExpired, f.reload(forged.ID).Status)

	late := f.order(entity.OrderExpired)
	require.NoError(t, f.notify(late, true))
	got := f.reload(late.ID)
	assert.Equal(t, entity.OrderCredited, got.Status)
	assert.Equal(t, "T1", got.ProviderTradeNo)
	assert.Equal(t, 1, f.wallets.total(), "credited once")
}

func TestFailedPayment(t *testing.T) {
	f := newFixture(t)
	o := f.order(entity.OrderPending)
	require.NoError(t, f.notify(o, false))
	got := f.reload(o.ID)
	assert.Equal(t, entity.OrderFailed, got.Status)
	assert.Nil(t, got.PaidAt)
	// a late success changes nothing
	require.NoError(t, f.notify(o, true))
	assert.Equal(t, entity.OrderFailed, f.reload(o.ID).Status)
	assert.Zero(t, f.wallets.total())
}

func TestNotifyRejectsBadCallbacks(t *testing.T) {
	f := newFixture(t)
	o := f.order(entity.OrderPending)

	err := f.s.HandleNotify(context.Background(), &Notify{OrderID: o.ID, Amount: o.Amount + 1, Success: true})
	assert.Equal(t, errorx.ErrorCodeInvalidRequest, errorx.GetCode(err))
	err = f.s.HandleNotify(context.Background(), &Notify{OrderID: o.ID + 1000, Amount: o.Amount, Success: true})
	assert.Equal(t, errorx.ErrorCodeNotFound, errorx.GetCode(err))

	assert.Equal(t, entity.OrderPending, f.reload(o.ID).Status)
	assert.Zero(t, f.wallets.total())
}

func TestFailureDoesNotOverwriteCredited(t *testing.T) {
	f := newFixture(t)
	o := f.order(entity.OrderPaid)
	stale := *o // claimed while paid ...
	ok, err := f.dao.MarkCredited(f.gdb(), o.ID, f.clock)
	require.NoError(t, err)
	require.True(t, ok) // ... credited by someone else meanwhile

	f.wallets.set(errPlatformDown)
	f.s.credit(context.Background(), &stale)
	got := f.reload(o.ID)
	assert.Equal(t, entity.OrderCredited, got.Status)
	assert.Equal(t, 0, got.CreditAttempts)
	assert.Nil(t, got.NextCreditAt)
	assert.Empty(t, got.CreditError)

	// marking again reports it was not paid
	ok, err = f.dao.MarkCredited(f.gdb(), o.ID, f.clock)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestNotifyLeasesOrderFromWorker(t *testing.T) {
	f := newFixture(t)
	o := f.order(entity.OrderPending)
	var claimed []*entity.PaymentOrder
	// while the callback is calling platform, the worker ticks (even a little
	// later): the order is leased to the callback, so the worker skips it
	f.wallets.hook = func() {
		var err error
		claimed, err = f.dao.ClaimDue(f.gdb(), f.clock.Add(f.s.cfg.CreditTimeout), f.s.lease(), creditBatch)
		require.NoError(t, err)
	}
	require.NoError(t, f.notify(o, true))
	assert.Empty(t, claimed)
	assert.Equal(t, 1, f.wallets.total())
	assert.Equal(t, entity.OrderCredited, f.reload(o.ID).Status)
}

func TestClaimDueLease(t *testing.T) {
	f := newFixture(t)
	o := f.order(entity.OrderPaid)
	lease := f.s.lease()

	list, err := f.dao.ClaimDue(f.gdb(), f.clock, lease, creditBatch)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.NotNil(t, f.reload(o.ID).NextCreditAt)
	assert.WithinDuration(t, f.clock.Add(lease), *f.reload(o.ID).NextCreditAt, 0)

	// leased: another worker (or replica) gets nothing
	list, err = f.dao.ClaimDue(f.gdb(), f.clock.Add(lease-time.Millisecond), lease, creditBatch)
	require.NoError(t, err)
	assert.Empty(t, list)

	// the claimer died: after the lease the order is claimable again
	list, err = f.dao.ClaimDue(f.gdb(), f.clock.Add(lease), lease, creditBatch)
	require.NoError(t, err)
	assert.Len(t, list, 1)
}

func TestClaimDueSkipsLockedRows(t *testing.T) {
	f := newFixture(t)
	locked := f.order(entity.OrderPaid)
	free := f.order(entity.OrderPaid)

	// another transaction holds the first row (a callback or another claim)
	tx := f.gdb().Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	_, err := f.dao.FindForUpdate(tx, locked.ID)
	require.NoError(t, err)

	done := make(chan []*entity.PaymentOrder, 1)
	go func() {
		list, err := f.dao.ClaimDue(f.gdb(), f.clock, f.s.lease(), creditBatch)
		assert.NoError(t, err)
		done <- list
	}()
	select {
	case list := <-done:
		require.Len(t, list, 1)
		assert.Equal(t, free.ID, list[0].ID)
	case <-time.After(5 * time.Second):
		t.Fatal("ClaimDue waited for a locked row instead of skipping it")
	}
}

// A callback is applied only once the provider's records confirm it: a
// forged one (valid signature, no such payment) changes nothing.
func TestNotifyNeedsTheProvidersConfirmation(t *testing.T) {
	f := newFixture(t)
	o := f.order(entity.OrderPending)
	forged := &Notify{OrderID: o.ID, Amount: o.Amount, Success: true, TradeNo: "FAKE"}
	err := f.s.HandleNotify(context.Background(), forged)
	assert.Equal(t, errorx.ErrorCodeInvalidRequest, errorx.GetCode(err))
	assert.Equal(t, entity.OrderPending, f.reload(o.ID).Status)

	// the provider has a payment, but another trade or outcome
	f.provider.record(o.ID, &Trade{Status: TradeFailed, Amount: o.Amount, TradeNo: "FAKE"})
	assert.Equal(t, errorx.ErrorCodeInvalidRequest, errorx.GetCode(f.s.HandleNotify(context.Background(), forged)))
	assert.Equal(t, entity.OrderPending, f.reload(o.ID).Status)
	assert.Empty(t, f.wallets.calls)
}

// A provider that cannot be asked gets 503, so it sends the callback again;
// the order waits.
func TestNotifyWhenTheProviderCannotBeAsked(t *testing.T) {
	f := newFixture(t)
	o := f.order(entity.OrderPending)
	f.provider.err = errors.New("provider down")
	err := f.notify(o, true)
	assert.Equal(t, apierr.CodeProviderUnavailable, errorx.GetCode(err))
	assert.Equal(t, entity.OrderPending, f.reload(o.ID).Status)

	f.provider.err = nil
	require.NoError(t, f.notify(o, true))
	assert.Equal(t, entity.OrderCredited, f.reload(o.ID).Status)
}

// Overdue pending orders are queried before they expire: one paid at the
// provider whose callback never came is paid and credited, one failed there
// fails, one it has nothing for expires, and one it cannot be asked about
// waits for the next run. Paid orders are left alone.
func TestExpireDueQueriesFirst(t *testing.T) {
	f := newFixture(t)
	lostCallback := f.order(entity.OrderPending)
	failed := f.order(entity.OrderPending)
	unpaid := f.order(entity.OrderPending)
	paid := f.order(entity.OrderPaid)
	f.provider.record(lostCallback.ID, &Trade{Status: TradePaid, Amount: 100, TradeNo: "T9"})
	f.provider.record(failed.ID, &Trade{Status: TradeFailed, Amount: 100, TradeNo: "T8"})

	f.clock = f.clock.Add(29 * time.Minute) // not overdue yet
	f.s.ExpireDue(context.Background())
	assert.Equal(t, entity.OrderPending, f.reload(unpaid.ID).Status)

	f.clock = f.clock.Add(2 * time.Minute)
	f.s.ExpireDue(context.Background())
	assert.Equal(t, entity.OrderCredited, f.reload(lostCallback.ID).Status)
	assert.Equal(t, "T9", f.reload(lostCallback.ID).ProviderTradeNo)
	assert.Equal(t, entity.OrderFailed, f.reload(failed.ID).Status)
	assert.Equal(t, entity.OrderExpired, f.reload(unpaid.ID).Status)
	assert.Equal(t, entity.OrderPaid, f.reload(paid.ID).Status)
}

// A trade for another amount never settles the order (the callback is
// rejected, and settle refuses it), so the order expires rather than being
// queried forever; reconciliation reports the charge.
func TestExpireDueExpiresAWrongAmount(t *testing.T) {
	f := newFixture(t)
	o := f.order(entity.OrderPending)
	f.provider.record(o.ID, &Trade{Status: TradePaid, Amount: 101, TradeNo: "T7"})
	f.clock = f.clock.Add(time.Hour)
	f.s.ExpireDue(context.Background())
	got := f.reload(o.ID)
	assert.Equal(t, entity.OrderExpired, got.Status)
	assert.Empty(t, got.ProviderTradeNo)
}

func TestExpireDueWaitsForTheProvider(t *testing.T) {
	f := newFixture(t)
	o := f.order(entity.OrderPending)
	f.provider.err = errors.New("provider down")
	f.clock = f.clock.Add(time.Hour)
	f.s.ExpireDue(context.Background())
	assert.Equal(t, entity.OrderPending, f.reload(o.ID).Status)
}
