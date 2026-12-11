package orders

// Crediting state machine against a real MySQL (testcontainers): the row
// locks, SKIP LOCKED claims and "status = paid" guards are SQL, so a fake
// DAO would not test them. Skipped with -short or without Docker.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"slotdemo/payment/cmd/migrate/migration/v202612100000"
	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/dao/orderd"
	"slotdemo/payment/internal/model/entity"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"go.uber.org/zap"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var (
	testGorm   *gorm.DB
	skipReason string
)

func TestMain(m *testing.M) {
	flag.Parse()
	var stop func()
	if testing.Short() {
		skipReason = "short mode"
	} else if g, s, err := startMySQL(); err != nil {
		skipReason = err.Error()
	} else {
		testGorm, stop = g, s
	}
	code := m.Run()
	if stop != nil {
		stop()
	}
	os.Exit(code)
}

func startMySQL() (*gorm.DB, func(), error) {
	ctx := context.Background()
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "mysql:8.4",
			ExposedPorts: []string{"3306/tcp"},
			Env:          map[string]string{"MYSQL_ROOT_PASSWORD": "test", "MYSQL_DATABASE": "payment_test"},
			WaitingFor:   wait.ForListeningPort("3306/tcp").WithStartupTimeout(2 * time.Minute),
		},
		Started: true,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("docker unavailable: %w", err)
	}
	stop := func() { _ = c.Terminate(context.Background()) }
	ep, err := c.Endpoint(ctx, "")
	if err != nil {
		stop()
		return nil, nil, err
	}
	dsn := "root:test@tcp(" + ep + ")/payment_test?parseTime=true&loc=UTC&charset=utf8mb4"
	// the port opens before MySQL accepts logins (init runs a temporary server)
	var g *gorm.DB
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if g, err = gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Discard}); err == nil {
			if sqlDB, _ := g.DB(); sqlDB.Ping() == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			stop()
			return nil, nil, fmt.Errorf("mysql not ready: %v", err)
		}
		time.Sleep(time.Second)
	}
	if err := v202612100000.GormMigration.Migrate(g); err != nil {
		stop()
		return nil, nil, err
	}
	return g, stop, nil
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
	t       *testing.T
	s       *Service
	dao     orderd.OrderDao
	wallets *fakeWallets
	clock   time.Time
}

var errPlatformDown = errors.New("platform unreachable")

func newFixture(t *testing.T) *fixture {
	t.Helper()
	if testGorm == nil {
		t.Skipf("mysql integration test: %s", skipReason)
	}
	require.NoError(t, testGorm.Exec("TRUNCATE TABLE payment_orders").Error)
	f := &fixture{t: t, dao: orderd.NewOrderDao(), wallets: &fakeWallets{},
		clock: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)}
	cfg := &config.Config{CreditTimeout: 5 * time.Second}
	f.s = NewService(cfg, testDB{g: testGorm}, f.dao, nil, f.wallets, zap.NewNop())
	f.s.now = func() time.Time { return f.clock }
	return f
}

func (f *fixture) gdb() *gorm.DB { return testGorm.Session(&gorm.Session{NewDB: true}) }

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

func (f *fixture) notify(o *entity.PaymentOrder, success bool) error {
	return f.s.HandleNotify(context.Background(), &Notify{OrderID: o.ID, Amount: o.Amount, Success: success, TradeNo: "T1"})
}

func requireTime(t *testing.T, want time.Time, got *time.Time) {
	t.Helper()
	require.NotNil(t, got)
	assert.True(t, want.Equal(*got), "want %s, got %s", want, got)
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
	requireTime(t, f.clock, got.PaidAt)
	requireTime(t, f.clock, got.CreditedAt)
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
	requireTime(t, f.clock.Add(Backoff(1)), got.NextCreditAt)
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
	requireTime(t, f.clock.Add(Backoff(2)), got.NextCreditAt)

	// platform is back: credited, exactly one successful deposit
	f.wallets.set(nil)
	f.clock = f.clock.Add(Backoff(2))
	f.s.CreditDue(context.Background())
	got = f.reload(o.ID)
	assert.Equal(t, entity.OrderCredited, got.Status)
	requireTime(t, f.clock, got.CreditedAt)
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
	for _, status := range []string{entity.OrderFailed, entity.OrderExpired, entity.OrderCredited, entity.OrderPaid} {
		t.Run(status, func(t *testing.T) {
			f := newFixture(t)
			o := f.order(status)
			require.NoError(t, f.notify(o, true))
			assert.Equal(t, status, f.reload(o.ID).Status)
			assert.Zero(t, f.wallets.total(), "a callback must not credit a %s order", status)
		})
	}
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
	requireTime(t, f.clock.Add(lease), f.reload(o.ID).NextCreditAt)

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

func TestExpireLeavesPaidOrders(t *testing.T) {
	f := newFixture(t)
	pending := f.order(entity.OrderPending)
	paid := f.order(entity.OrderPaid)
	n, err := f.dao.ExpirePending(f.gdb(), f.clock.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
	assert.Equal(t, entity.OrderExpired, f.reload(pending.ID).Status)
	assert.Equal(t, entity.OrderPaid, f.reload(paid.ID).Status)
}
