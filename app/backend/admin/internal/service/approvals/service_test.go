package approvals

import (
	"context"
	"errors"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"slotdemo/admin/cmd/migrate/migration"
	"slotdemo/admin/internal/config"
	"slotdemo/admin/internal/dao/admind"
	"slotdemo/admin/internal/dao/approvald"
	"slotdemo/admin/internal/dao/auditd"
	"slotdemo/admin/internal/model/entity"
	"slotdemo/admin/internal/service/audit"
	"slotdemo/admin/internal/service/members"
	"slotdemo/admin/internal/service/rbac"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/testenv"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var mysqlEnv = testenv.MySQL{Init: func(g *gorm.DB) error {
	return gormigrate.New(g, gormigrate.DefaultOptions, migration.GetGormMigrations()).Migrate()
}}

func TestMain(m *testing.M) {
	code := m.Run()
	mysqlEnv.Stop()
	os.Exit(code)
}

type testDB struct {
	db.MysqlDB
	g *gorm.DB
}

func (d testDB) Session() *gorm.DB { return d.g.Session(&gorm.Session{NewDB: true}) }

// wallet stands in for members and platform: it checks like CheckAdjust
// (a bonus-only role makes no correction) and applies each idempotency key
// once, as platform does.
type wallet struct {
	mu      sync.Mutex
	entries map[string]*members.LedgerEntry // by key
	applied int                             // calls that moved money
	fail    bool                            // platform down
}

func (w *wallet) CheckAdjust(_ context.Context, by members.Actor, id uint64, in members.AdjustInput) (*members.Detail, members.AdjustInput, error) {
	if in.Kind == members.AdjustCorrection && !rbac.Allowed(by.Admin.Role, rbac.PermWalletAdjust) {
		return nil, in, errorx.Errorf(errorx.ErrorCodeForbidden, "your role may give bonuses only")
	}
	return &members.Detail{Member: members.Member{ID: strconv.FormatUint(id, 10), Email: "p@example.com"}}, in, nil
}

func (w *wallet) ApplyAdjust(_ context.Context, _ members.Actor, m *members.Detail, in members.AdjustInput, _ *members.Approval) (*members.LedgerEntry, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.fail {
		return nil, errors.New("platform: unavailable")
	}
	if e, ok := w.entries[in.IdempotencyKey]; ok {
		return e, nil
	}
	w.applied++
	e := &members.LedgerEntry{ID: "L" + strconv.Itoa(w.applied), UserID: m.ID, Amount: in.Amount}
	w.entries[in.IdempotencyKey] = e
	return e, nil
}

type fixture struct {
	g      *gorm.DB
	svc    *Service
	wallet *wallet
	clock  time.Time
}

const credit = members.CreditCents

func newFixture(t *testing.T) *fixture {
	g := mysqlEnv.DB(t)
	for _, table := range []string{"adjust_requests", "audit_logs"} {
		require.NoError(t, g.Exec("DELETE FROM "+table).Error)
	}
	mysql := testDB{g: g}
	f := &fixture{g: g, wallet: &wallet{entries: map[string]*members.LedgerEntry{}}, clock: time.Now()}
	cfg := &config.Config{ApprovalThreshold: 10000, ApprovalTTL: 24 * time.Hour}
	au := audit.NewService(mysql, auditd.NewAuditDao(), admind.NewAdminDao(), zap.NewNop())
	f.svc = NewService(cfg, mysql, approvald.NewRequestDao(), f.wallet, au, zap.NewNop())
	f.svc.now = func() time.Time { return f.clock }
	return f
}

func admin(id uint64, role string) members.Actor {
	return members.Actor{Admin: &entity.AdminUser{ID: id, Email: "a" + strconv.FormatUint(id, 10) + "@example.com", Role: role}, IP: "10.0.0.3"}
}

var (
	asker    = admin(1, rbac.RoleOperator)
	approver = admin(2, rbac.RoleSuperAdmin)
	finance  = admin(3, rbac.RoleFinance)
)

func correction(amount int64, key string) members.AdjustInput {
	return members.AdjustInput{Kind: members.AdjustCorrection, Amount: amount, Reason: "refund", IdempotencyKey: key}
}

func (f *fixture) audits(t *testing.T, action string) int64 {
	var n int64
	require.NoError(t, f.g.Model(&entity.AuditLog{}).Where("action = ?", action).Count(&n).Error)
	return n
}

func id(t *testing.T, r *Request) uint64 {
	n, err := strconv.ParseUint(r.ID, 10, 64)
	require.NoError(t, err)
	return n
}

func code(err error) errorx.ErrorCode { return errorx.GetCode(err) }

func TestNeeded(t *testing.T) {
	f := newFixture(t)
	assert.False(t, f.svc.Needed(10000*credit))
	assert.True(t, f.svc.Needed(10000*credit+1))
	assert.True(t, f.svc.Needed(-10000*credit-1))
	f.svc.cfg.ApprovalThreshold = 0
	assert.False(t, f.svc.Needed(1_000_000*credit), "0: no approvals")
}

func TestAskThenApprove(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	r, err := f.svc.Ask(ctx, asker, 7, correction(20000*credit, "key-ask-1"))
	require.NoError(t, err)
	assert.Equal(t, entity.RequestPending, r.Status)
	assert.Equal(t, "p@example.com", r.MemberEmail)
	assert.WithinDuration(t, f.clock.Add(24*time.Hour), r.ExpiresAt, time.Second)
	assert.Zero(t, f.wallet.applied, "asking moves no money")
	assert.EqualValues(t, 1, f.audits(t, audit.ActionAdjustRequest))

	// a retry answers the same request; the key of another adjustment is refused
	again, err := f.svc.Ask(ctx, asker, 7, correction(20000*credit, "key-ask-1"))
	require.NoError(t, err)
	assert.Equal(t, r.ID, again.ID)
	assert.EqualValues(t, 1, f.audits(t, audit.ActionAdjustRequest))
	_, err = f.svc.Ask(ctx, asker, 7, correction(30000*credit, "key-ask-1"))
	assert.Equal(t, errorx.ErrorCodeConflict, code(err))

	// never by whoever asked; never by a role that could not make it
	_, err = f.svc.Approve(ctx, asker, id(t, r))
	assert.Equal(t, errorx.ErrorCodeForbidden, code(err))
	_, err = f.svc.Approve(ctx, finance, id(t, r))
	assert.Equal(t, errorx.ErrorCodeForbidden, code(err))
	assert.Zero(t, f.wallet.applied)

	done, err := f.svc.Approve(ctx, approver, id(t, r))
	require.NoError(t, err)
	assert.Equal(t, entity.RequestApproved, done.Status)
	assert.Equal(t, "L1", done.LedgerID)
	assert.Equal(t, "a2@example.com", done.DecidedByEmail)
	assert.Equal(t, 1, f.wallet.applied)

	// approved: a retry answers it, moving nothing; it cannot be rejected
	again, err = f.svc.Approve(ctx, approver, id(t, r))
	require.NoError(t, err)
	assert.Equal(t, "L1", again.LedgerID)
	assert.Equal(t, 1, f.wallet.applied)
	_, err = f.svc.Reject(ctx, approver, id(t, r), "too late")
	assert.Equal(t, errorx.ErrorCodeConflict, code(err))
}

func TestExpired(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	r, err := f.svc.Ask(ctx, asker, 7, correction(20000*credit, "key-exp-1"))
	require.NoError(t, err)
	f.clock = r.ExpiresAt
	_, err = f.svc.Approve(ctx, approver, id(t, r))
	assert.Equal(t, errorx.ErrorCodeConflict, code(err))
	assert.Zero(t, f.wallet.applied)

	list, total, err := f.svc.List(ctx, entity.RequestExpired, 0, 20)
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	assert.Equal(t, entity.RequestExpired, list[0].Status)
	_, total, err = f.svc.List(ctx, entity.RequestPending, 0, 20)
	require.NoError(t, err)
	assert.Zero(t, total)
}

// The money did not move (platform down): the request waits again, and a
// retry approves it.
func TestApproveFailsThenRetries(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	r, err := f.svc.Ask(ctx, asker, 7, correction(-20000*credit, "key-fail-1"))
	require.NoError(t, err)
	f.wallet.fail = true
	_, err = f.svc.Approve(ctx, approver, id(t, r))
	require.Error(t, err)
	list, _, err := f.svc.List(ctx, entity.RequestPending, 0, 20)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, entity.RequestPending, list[0].Status)
	assert.Empty(t, list[0].DecidedBy)

	f.wallet.fail = false
	done, err := f.svc.Approve(ctx, approver, id(t, r))
	require.NoError(t, err)
	assert.Equal(t, entity.RequestApproved, done.Status)
	assert.Equal(t, 1, f.wallet.applied)
}

// Two approvers at once: the money moves once, by the request's key.
func TestApproveRace(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	r, err := f.svc.Ask(ctx, asker, 7, correction(20000*credit, "key-race-1"))
	require.NoError(t, err)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, a := range []members.Actor{approver, admin(4, rbac.RoleSuperAdmin)} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.svc.Approve(ctx, a, id(t, r))
		}()
	}
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	assert.Equal(t, 1, f.wallet.applied)
	got, err := f.svc.answer(ctx, id(t, r))
	require.NoError(t, err)
	assert.Equal(t, entity.RequestApproved, got.Status)
}

func TestReject(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	r, err := f.svc.Ask(ctx, asker, 7, correction(20000*credit, "key-rej-1"))
	require.NoError(t, err)

	_, err = f.svc.Reject(ctx, approver, id(t, r), "  ")
	assert.Equal(t, errorx.ErrorCodeInvalidRequest, code(err))
	// a role that could not approve it cannot reject it either
	_, err = f.svc.Reject(ctx, finance, id(t, r), "no")
	assert.Equal(t, errorx.ErrorCodeForbidden, code(err))

	// whoever asked withdraws it
	done, err := f.svc.Reject(ctx, asker, id(t, r), "wrong amount")
	require.NoError(t, err)
	assert.Equal(t, entity.RequestRejected, done.Status)
	assert.Equal(t, "wrong amount", done.DecisionReason)
	assert.EqualValues(t, 1, f.audits(t, audit.ActionAdjustReject))
	_, err = f.svc.Approve(ctx, approver, id(t, r))
	assert.Equal(t, errorx.ErrorCodeConflict, code(err))
	_, err = f.svc.Reject(ctx, approver, id(t, r), "again")
	assert.Equal(t, errorx.ErrorCodeConflict, code(err))
	assert.Zero(t, f.wallet.applied)

	_, err = f.svc.Reject(ctx, approver, 999999, "none")
	assert.ErrorIs(t, err, errorx.NotFoundError)
}
