package spins

// The spin state machine against a real MySQL and Redis (testcontainers) and
// a fake platform: the status guards and row locks are SQL, and what matters
// is which calls reach platform. Skipped with -short or without Docker.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"slotdemo/game/cmd/migrate/migration"
	"slotdemo/game/internal/config"
	"slotdemo/game/internal/dao/roundd"
	"slotdemo/game/internal/dao/settingd"
	"slotdemo/game/internal/model/entity"
	"slotdemo/game/internal/protocol"
	"slotdemo/game/internal/service/events"
	"slotdemo/game/internal/service/platformclient"
	"slotdemo/game/internal/service/settings"
	"slotdemo/game/internal/slot"
	"slotdemo/pkg/apierr"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/outbox"
	"go.uber.org/zap"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var (
	testGorm   *gorm.DB
	testRedis  redis.UniversalClient
	skipReason string
	nextUser   atomic.Uint64
)

func TestMain(m *testing.M) {
	flag.Parse()
	var stops []func()
	if testing.Short() {
		skipReason = "short mode"
	} else if err := start(&stops); err != nil {
		skipReason = err.Error()
	}
	code := m.Run()
	for _, stop := range stops {
		stop()
	}
	os.Exit(code)
}

func container(ctx context.Context, image, port string, env map[string]string, stops *[]func()) (string, error) {
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: image, ExposedPorts: []string{port}, Env: env,
			WaitingFor: wait.ForListeningPort(port).WithStartupTimeout(2 * time.Minute),
		},
		Started: true,
	})
	if err != nil {
		return "", fmt.Errorf("docker unavailable: %w", err)
	}
	*stops = append(*stops, func() { _ = c.Terminate(context.Background()) })
	return c.Endpoint(ctx, "")
}

func start(stops *[]func()) error {
	ctx := context.Background()
	ep, err := container(ctx, "mysql:8.4", "3306/tcp",
		map[string]string{"MYSQL_ROOT_PASSWORD": "test", "MYSQL_DATABASE": "game_test"}, stops)
	if err != nil {
		return err
	}
	dsn := "root:test@tcp(" + ep + ")/game_test?parseTime=true&loc=UTC&charset=utf8mb4"
	// the port opens before MySQL accepts logins (init runs a temporary server)
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if testGorm, err = gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Discard}); err == nil {
			if sqlDB, _ := testGorm.DB(); sqlDB.Ping() == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("mysql not ready: %v", err)
		}
		time.Sleep(time.Second)
	}
	if err := gormigrate.New(testGorm, gormigrate.DefaultOptions, migration.GetGormMigrations()).Migrate(); err != nil {
		return err
	}
	rep, err := container(ctx, "redis:7-alpine", "6379/tcp", nil, stops)
	if err != nil {
		return err
	}
	testRedis = redis.NewClient(&redis.Options{Addr: rep})
	return nil
}

// testDB serves the container's connection as the service's MysqlDB.
type testDB struct {
	db.MysqlDB
	g *gorm.DB
}

func (d testDB) Session() *gorm.DB { return d.g.Session(&gorm.Session{NewDB: true}) }

// Behaviours of a fake platform endpoint.
const (
	ok         = "ok"
	refuse     = "refuse"      // 409 InsufficientBalance, nothing applied
	fail       = "fail"        // 500, nothing applied
	applyFail  = "apply-fail"  // applied, then 500: the caller cannot tell
	rolledBack = "rolled-back" // 409 TransactionRolledBack
)

type call struct{ Op, TxID, RefTxID string }

// fakePlatform keeps one balance per player and answers debit, credit and
// rollback idempotently by tx_id, like platform does.
type fakePlatform struct {
	mu      sync.Mutex
	mode    map[string]string // op → behaviour, ok when unset
	balance map[string]int64
	applied map[string]int64 // tx_id → amount moved
	answers map[string]int64 // tx_id → balance answered first: a retry gets it again
	calls   []call
}

func newFakePlatform(t *testing.T) (*fakePlatform, *httptest.Server) {
	f := &fakePlatform{mode: map[string]string{}, balance: map[string]int64{}, applied: map[string]int64{}, answers: map[string]int64{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakePlatform) set(op, mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mode[op] = mode
}

func (f *fakePlatform) ops() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.calls))
	for i, c := range f.calls {
		out[i] = c.Op
	}
	return out
}

// deposit changes a balance outside any round, as a top-up does.
func (f *fakePlatform) deposit(userID uint64, amount int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.balance[strconv.FormatUint(userID, 10)] += amount
}

func (f *fakePlatform) serve(w http.ResponseWriter, r *http.Request) {
	const wallets = "/internal/v1/wallets/"
	if len(r.URL.Path) > len(wallets) && r.URL.Path[:len(wallets)] == wallets {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.mode["balance"] == fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"balance": f.balance[r.URL.Path[len(wallets):]]}})
		return
	}
	var in struct {
		UserID  string `json:"user_id"`
		TxID    string `json:"tx_id"`
		RefTxID string `json:"ref_tx_id"`
		Amount  int64  `json:"amount"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	op := r.URL.Path[len("/internal/v1/rounds/"):]
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{op, in.TxID, in.RefTxID})
	if _, seen := f.balance[in.UserID]; !seen {
		f.balance[in.UserID] = 1_000_00
	}
	answer := func(status int, code string) {
		w.WriteHeader(status)
		if status == http.StatusOK {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"tx_id": in.TxID, "balance": f.answers[in.TxID], "entry_id": "1"}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": code, "message": code}})
	}
	switch f.mode[op] {
	case refuse:
		answer(http.StatusConflict, string(apierr.CodeInsufficientBalance))
		return
	case rolledBack:
		answer(http.StatusConflict, string(apierr.CodeTransactionRolledBack))
		return
	case fail:
		answer(http.StatusInternalServerError, "Failure")
		return
	}
	if _, done := f.applied[in.TxID]; !done {
		var amount int64
		switch op {
		case "debit":
			amount = -in.Amount
		case "credit":
			amount = in.Amount
		case "rollback":
			amount = -f.applied[in.RefTxID] // refund the debit, if it was applied
		}
		f.applied[in.TxID] = amount
		f.balance[in.UserID] += amount
		f.answers[in.TxID] = f.balance[in.UserID]
	}
	if f.mode[op] == applyFail {
		answer(http.StatusInternalServerError, "Failure")
		return
	}
	answer(http.StatusOK, "")
}

type fixture struct {
	svc      *Service
	recovery *Recovery
	platform *fakePlatform
	pushes   *pushes
	user     uint64
}

type push struct {
	UserID  uint64
	Balance int64
	Reason  string
}

// pushes records the recovery worker's balance pushes.
type pushes struct {
	mu   sync.Mutex
	list []push
}

func (p *pushes) Balance(_ context.Context, userID uint64, balance int64, reason, _ string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list = append(p.list, push{userID, balance, reason})
}

func (p *pushes) all() []push {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]push(nil), p.list...)
}

func setup(t *testing.T) *fixture {
	t.Helper()
	if skipReason != "" {
		t.Skip(skipReason)
	}
	fp, srv := newFakePlatform(t)
	cfg := &config.Config{Bets: []int64{1, 2, 5}, PlatformInternalURL: srv.URL, PlatformTimeout: 2 * time.Second}
	mdb := testDB{g: testGorm}
	svc := &Service{
		mysql: mdb, redis: func() redis.UniversalClient { return testRedis }, rounds: roundd.NewRoundDao(),
		platform: platformclient.New(cfg, "test-token"), settings: settings.NewService(cfg, mdb, settingd.NewSettingDao()),
		events: events.NewWriter(events.ProvideStore()), lockTTL: 10 * time.Second, rng: slot.CryptoRNG{}, logger: zap.NewNop(),
	}
	// age < 0 lets the worker pick rounds just written
	ps := &pushes{}
	rec := &Recovery{spins: svc, push: ps, age: -time.Second, logger: zap.NewNop()}
	return &fixture{svc: svc, recovery: rec, platform: fp, pushes: ps, user: 1_000_000 + nextUser.Add(1)}
}

func (f *fixture) spin(t *testing.T, reqID string, bet int64) (*protocol.SpinResult, error) {
	t.Helper()
	return f.svc.Spin(context.Background(), f.user, protocol.SpinRequest{ReqID: reqID, GameCode: slot.CosmicCascade.Code, Bet: bet})
}

// round reads the player's round by req_id; nil when there is none.
func (f *fixture) round(t *testing.T, reqID string) *entity.Round {
	t.Helper()
	r, err := f.svc.rounds.FindByReqID(testGorm, strconv.FormatUint(f.user, 10)+":"+reqID)
	require.NoError(t, err)
	return r
}

func (f *fixture) balance() int64 {
	f.platform.mu.Lock()
	defer f.platform.mu.Unlock()
	return f.platform.balance[strconv.FormatUint(f.user, 10)]
}

// settledEvents counts the round.settled outbox rows of a round.
func settledEvents(t *testing.T, roundID uint64) int64 {
	t.Helper()
	var n int64
	require.NoError(t, testGorm.Table(outbox.DefaultTable).
		Where("topic = ? AND JSON_UNQUOTE(JSON_EXTRACT(CONVERT(payload USING utf8mb4), '$.round_id')) = ?", events.RoundSettled, strconv.FormatUint(roundID, 10)).
		Count(&n).Error)
	return n
}

const bet = 2 * config.CreditCents

func assertCode(t *testing.T, err error, code errorx.ErrorCode) {
	t.Helper()
	require.Error(t, err)
	assert.Equal(t, code, errorx.GetCode(err), "%v", err)
}

func TestSpinSettles(t *testing.T) {
	f := setup(t)
	res, err := f.spin(t, "settle-0001", bet)
	require.NoError(t, err)

	r := f.round(t, "settle-0001")
	require.NotNil(t, r)
	assert.Equal(t, entity.RoundSettled, r.Status)
	assert.Equal(t, []string{"debit", "credit"}, f.platform.ops())
	assert.Equal(t, f.balance(), res.Balance)
	assert.Equal(t, int64(1_000_00)-bet+r.Win, res.Balance)
	assert.EqualValues(t, 1, settledEvents(t, r.ID))

	// a retry answers from the round and calls nothing
	again, err := f.spin(t, "settle-0001", bet)
	require.NoError(t, err)
	assert.Equal(t, res.RoundID, again.RoundID)
	assert.Len(t, f.platform.ops(), 2)
}

func TestDebitRefusedDropsTheRound(t *testing.T) {
	f := setup(t)
	f.platform.set("debit", refuse)
	_, err := f.spin(t, "refused-001", bet)
	assertCode(t, err, apierr.CodeInsufficientBalance)

	assert.Nil(t, f.round(t, "refused-001"), "a refused round is deleted")
	assert.Equal(t, []string{"debit"}, f.platform.ops(), "nothing to roll back")
	st, err := f.svc.rounds.FindState(testGorm, f.user, slot.CosmicCascade.Code)
	require.NoError(t, err)
	if st != nil {
		assert.Zero(t, st.FreeSpinsLeft, "feature state not advanced")
	}
}

func TestDebitUnknownIsRolledBack(t *testing.T) {
	f := setup(t)
	f.platform.set("debit", applyFail) // the bet is taken, but game cannot tell
	_, err := f.spin(t, "unknown-001", bet)
	assertCode(t, err, apierr.CodeWalletUnavailable)

	r := f.round(t, "unknown-001")
	require.NotNil(t, r)
	assert.Equal(t, entity.RoundRolledBack, r.Status)
	assert.Equal(t, []string{"debit", "rollback"}, f.platform.ops())
	assert.Equal(t, r.DebitTxID(), f.platform.calls[1].RefTxID)
	assert.Equal(t, int64(1_000_00), f.balance(), "the bet is refunded")
	assert.Zero(t, settledEvents(t, r.ID))

	_, err = f.spin(t, "unknown-001", bet)
	assertCode(t, err, apierr.CodeSpinCancelled)
}

func TestRollbackFailureIsRecovered(t *testing.T) {
	f := setup(t)
	f.platform.set("debit", applyFail)
	f.platform.set("rollback", fail)
	_, err := f.spin(t, "stuck-00001", bet)
	assertCode(t, err, apierr.CodeWalletUnavailable)

	r := f.round(t, "stuck-00001")
	require.NotNil(t, r)
	assert.Equal(t, entity.RoundPending, r.Status, "left for the recovery worker")
	_, err = f.spin(t, "stuck-00001", bet)
	assertCode(t, err, errorx.ErrorCodeConflict)

	// platform answers again: the worker rolls the round back
	f.platform.set("rollback", ok)
	f.recovery.run(context.Background())
	assert.Equal(t, entity.RoundRolledBack, f.round(t, "stuck-00001").Status)
	assert.Equal(t, int64(1_000_00), f.balance())
	_, err = f.spin(t, "stuck-00001", bet)
	assertCode(t, err, apierr.CodeSpinCancelled)
}

func TestCreditFailureIsRecovered(t *testing.T) {
	f := setup(t)
	f.platform.set("credit", fail)
	res, err := f.spin(t, "credit-0001", bet)
	require.NoError(t, err, "the bet was taken: the result is shown, the win follows")

	r := f.round(t, "credit-0001")
	require.NotNil(t, r)
	assert.Equal(t, entity.RoundDebited, r.Status)
	assert.Equal(t, int64(1_000_00)-bet, f.balance())
	assert.Equal(t, f.balance()+r.Win, res.Balance)
	assert.Zero(t, settledEvents(t, r.ID))

	f.platform.set("credit", ok)
	f.recovery.run(context.Background())
	f.recovery.run(context.Background()) // nothing left: no second credit or event
	r = f.round(t, "credit-0001")
	assert.Equal(t, entity.RoundSettled, r.Status)
	assert.Equal(t, int64(1_000_00)-bet+r.Win, f.balance())
	assert.Equal(t, f.balance(), r.BalanceAfter)
	assert.EqualValues(t, 1, settledEvents(t, r.ID))
	assert.Equal(t, []string{"debit", "credit", "credit"}, f.platform.ops())
	assert.Equal(t, []push{{f.user, f.balance(), protocol.ReasonPayout}}, f.pushes.all(), "pushed once")
}

func TestFreeSpinSkipsDebit(t *testing.T) {
	f := setup(t)
	require.NoError(t, testGorm.Create(&entity.PlayerGameState{
		UserID: f.user, GameCode: slot.CosmicCascade.Code, FreeSpinsLeft: 3, FreeSpinBet: bet, FreeSpinMultiplier: 0, UpdatedAt: time.Now(),
	}).Error)

	_, err := f.spin(t, "free-000001", 5*config.CreditCents) // the requested bet is ignored
	require.NoError(t, err)
	r := f.round(t, "free-000001")
	require.NotNil(t, r)
	assert.Zero(t, r.Bet)
	assert.True(t, r.IsFreeSpin)
	assert.Equal(t, entity.RoundSettled, r.Status)
	assert.Equal(t, []string{"credit"}, f.platform.ops())

	// a free spin whose credit fails is finished by the worker, never rolled back
	f.platform.set("credit", fail)
	_, err = f.spin(t, "free-000002", bet)
	require.NoError(t, err)
	assert.Equal(t, entity.RoundDebited, f.round(t, "free-000002").Status)
	f.platform.set("credit", ok)
	f.recovery.run(context.Background())
	assert.Equal(t, entity.RoundSettled, f.round(t, "free-000002").Status)
	assert.NotContains(t, f.platform.ops(), "debit")
	assert.NotContains(t, f.platform.ops(), "rollback")
}

// The last free spin of a feature whose credit fails has still been played:
// the player gets its result, with the free spins it leaves, and no balance
// until the worker pays the win and pushes it.
func TestFreeSpinCreditFailureStillAnswers(t *testing.T) {
	f := setup(t)
	require.NoError(t, testGorm.Create(&entity.PlayerGameState{
		UserID: f.user, GameCode: slot.CosmicCascade.Code, FreeSpinsLeft: 1, FreeSpinBet: bet, UpdatedAt: time.Now(),
	}).Error)
	f.platform.set("credit", fail)

	res, err := f.spin(t, "lastfree-01", bet)
	require.NoError(t, err)
	assert.True(t, res.BalancePending)
	assert.Zero(t, res.Balance)
	require.NotNil(t, res.FreeSpin)
	st, err := f.svc.rounds.FindState(testGorm, f.user, slot.CosmicCascade.Code)
	require.NoError(t, err)
	assert.Equal(t, int(st.FreeSpinsLeft), res.FreeSpin.Left, "the result tells the client what is left")

	again, err := f.spin(t, "lastfree-01", bet) // a retry gets the same answer
	require.NoError(t, err)
	assert.Equal(t, res.RoundID, again.RoundID)
	assert.True(t, again.BalancePending)
	assert.Equal(t, []string{"credit"}, f.platform.ops(), "no debit for the free spin; a retry calls nothing")

	f.platform.set("credit", ok)
	f.recovery.run(context.Background())
	r := f.round(t, "lastfree-01")
	assert.Equal(t, entity.RoundSettled, r.Status)
	assert.Equal(t, []push{{f.user, f.balance(), protocol.ReasonPayout}}, f.pushes.all())

	settled, err := f.spin(t, "lastfree-01", bet)
	require.NoError(t, err)
	assert.False(t, settled.BalancePending)
	assert.Equal(t, f.balance(), settled.Balance)
}

func TestOtherRefusalDropsTheRound(t *testing.T) {
	// a refusal other than the balance (here: a rollback of this debit
	// arrived first) took nothing either: the round is dropped
	f := setup(t)
	f.platform.set("debit", rolledBack)
	_, err := f.spin(t, "late-000001", bet)
	assertCode(t, err, apierr.CodeWalletUnavailable)
	assert.Nil(t, f.round(t, "late-000001"))
	assert.Equal(t, []string{"debit"}, f.platform.ops())
	assert.Equal(t, int64(1_000_00), f.balance())
}

// A credit that platform applied but whose answer was lost is retried by the
// worker, and platform answers the balance of the first attempt. The push
// must carry the current balance, which a deposit has changed since.
func TestPayoutPushIsTheCurrentBalance(t *testing.T) {
	f := setup(t)
	f.platform.set("credit", applyFail)
	_, err := f.spin(t, "stale-00001", bet)
	require.NoError(t, err)
	r := f.round(t, "stale-00001")
	require.Equal(t, entity.RoundDebited, r.Status)

	f.platform.deposit(f.user, 50*config.CreditCents)
	f.platform.set("credit", ok)
	f.recovery.run(context.Background())

	r = f.round(t, "stale-00001")
	assert.Equal(t, entity.RoundSettled, r.Status)
	assert.Equal(t, f.balance()-50*config.CreditCents, r.BalanceAfter, "the round keeps the balance its credit made")
	assert.Equal(t, []push{{f.user, f.balance(), protocol.ReasonPayout}}, f.pushes.all())
}

func TestPayoutNotPushedWithoutBalance(t *testing.T) {
	f := setup(t)
	f.platform.set("credit", fail)
	_, err := f.spin(t, "nobal-00001", bet)
	require.NoError(t, err)
	f.platform.set("credit", ok)
	f.platform.set("balance", fail)
	f.recovery.run(context.Background())
	assert.Equal(t, entity.RoundSettled, f.round(t, "nobal-00001").Status, "the round is settled all the same")
	assert.Empty(t, f.pushes.all())
}
