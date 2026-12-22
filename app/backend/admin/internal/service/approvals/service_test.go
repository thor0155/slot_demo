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
	"slotdemo/pkg/apierr"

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

// errRefused stands for a refusal of platform (InsufficientBalance, say).
var errRefused = errors.New("platform: refused")

// wallet stands in for members and platform: it checks like CheckAdjust
// (a bonus-only role makes no correction) and applies each idempotency key
// once, as platform does.
type wallet struct {
	mu      sync.Mutex
	entries map[string]*members.LedgerEntry // by key
	calls   int                             // ApplyAdjust calls: the money and the audit entry
	applied int                             // calls that moved money
	refuse  bool                            // platform refuses
	lost    bool                            // the money moves, the answer is lost
}

func (w *wallet) CheckAdjust(_ context.Context, by members.Actor, id uint64, in members.AdjustInput) (*members.Detail, members.AdjustInput, error) {
	if in.Kind == members.AdjustCorrection && !rbac.Allowed(by.Admin.Role, rbac.PermWalletAdjust) {
		return nil, in, errorx.Errorf(errorx.ErrorCodeForbidden, "your role may give bonuses only")
	}
	return &members.Detail{Member: members.Member{ID: strconv.FormatUint(id, 10), Email: "p@example.com"}}, in, nil
}

func (w *wallet) ApplyAdjust(_ context.Context, _ members.Actor, m *members.Detail, in members.AdjustInput, _ *members.Approval) (*members.LedgerEntry, error) {
	w.mu.Lock()
	w.calls++
	w.mu.Unlock()
	// as long as a call to platform: an approver racing this one would be
	// in by now
	time.Sleep(50 * time.Millisecond)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.refuse {
		return nil, errRefused
	}
	e, ok := w.entries[in.IdempotencyKey]
	if !ok {
		w.applied++
		e = &members.LedgerEntry{ID: "L" + strconv.Itoa(w.applied), UserID: m.ID, Amount: in.Amount}
		w.entries[in.IdempotencyKey] = e
	}
	if w.lost {
		return nil, errors.New("platform: deadline exceeded")
	}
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
	f.svc.refused = func(err error) bool { return errors.Is(err, errRefused) }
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
	assert.Equal(t, apierr.CodeOwnRequest, code(err))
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
	assert.Equal(t, apierr.CodeRequestClosed, code(err))
}

func TestExpired(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	r, err := f.svc.Ask(ctx, asker, 7, correction(20000*credit, "key-exp-1"))
	require.NoError(t, err)
	f.clock = r.ExpiresAt
	_, err = f.svc.Approve(ctx, approver, id(t, r))
	assert.Equal(t, apierr.CodeRequestClosed, code(err))
	assert.Zero(t, f.wallet.applied)
	// expired is closed: neither rejected nor withdrawn
	_, err = f.svc.Reject(ctx, approver, id(t, r), "too late")
	assert.Equal(t, apierr.CodeRequestClosed, code(err))
	_, err = f.svc.Reject(ctx, asker, id(t, r), "too late")
	assert.Equal(t, apierr.CodeRequestClosed, code(err))
	assert.Zero(t, f.audits(t, audit.ActionAdjustReject))

	list, total, err := f.svc.List(ctx, entity.RequestExpired, 0, 20)
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	assert.Equal(t, entity.RequestExpired, list[0].Status)
	_, total, err = f.svc.List(ctx, entity.RequestPending, 0, 20)
	require.NoError(t, err)
	assert.Zero(t, total)
}

// Platform refused, so the money did not move: the request waits again,
// and a retry approves it.
func TestApproveRefusedThenRetries(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	r, err := f.svc.Ask(ctx, asker, 7, correction(-20000*credit, "key-fail-1"))
	require.NoError(t, err)
	f.wallet.refuse = true
	_, err = f.svc.Approve(ctx, approver, id(t, r))
	require.Error(t, err)
	list, _, err := f.svc.List(ctx, entity.RequestPending, 0, 20)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, entity.RequestPending, list[0].Status)
	assert.Empty(t, list[0].DecidedBy)

	f.wallet.refuse = false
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
	// one holds the request; the other is told it is being approved (or,
	// coming late, answered the approved request)
	assert.Equal(t, 1, f.wallet.calls, "only one approver reaches the money and the audit entry")
	assert.Equal(t, 1, f.wallet.applied)
	for _, err := range errs {
		if err != nil {
			assert.Equal(t, apierr.CodeApprovalInProgress, code(err))
		}
	}
	assert.False(t, errs[0] != nil && errs[1] != nil, "one approves: %v", errs)
	got, err := f.svc.answer(ctx, id(t, r))
	require.NoError(t, err)
	assert.Equal(t, entity.RequestApproved, got.Status)
}

// The answer of platform was lost: the money may have moved, so the request
// stays approving. It cannot be rejected and does not expire; after the
// hold it is approved again, with its key, and the money moves once.
func TestApproveOutcomeUnknown(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	r, err := f.svc.Ask(ctx, asker, 7, correction(20000*credit, "key-lost-1"))
	require.NoError(t, err)
	f.wallet.lost = true
	_, err = f.svc.Approve(ctx, approver, id(t, r))
	require.Error(t, err)
	assert.Equal(t, 1, f.wallet.applied, "the money moved")
	f.wallet.lost = false

	got, err := f.svc.answer(ctx, id(t, r))
	require.NoError(t, err)
	assert.Equal(t, entity.RequestApproving, got.Status)
	_, err = f.svc.Reject(ctx, asker, id(t, r), "withdraw")
	assert.Equal(t, apierr.CodeApprovalInProgress, code(err))
	_, err = f.svc.Reject(ctx, approver, id(t, r), "no")
	assert.Equal(t, apierr.CodeApprovalInProgress, code(err))
	// held: not approved again at once, by anyone
	_, err = f.svc.Approve(ctx, admin(4, rbac.RoleSuperAdmin), id(t, r))
	assert.Equal(t, apierr.CodeApprovalInProgress, code(err))
	assert.Equal(t, 1, f.wallet.calls)

	// past its expiry and the hold: still approving, and approved now
	f.clock = r.ExpiresAt.Add(time.Minute)
	got, err = f.svc.answer(ctx, id(t, r))
	require.NoError(t, err)
	assert.Equal(t, entity.RequestApproving, got.Status, "never expired")
	done, err := f.svc.Approve(ctx, admin(4, rbac.RoleSuperAdmin), id(t, r))
	require.NoError(t, err)
	assert.Equal(t, entity.RequestApproved, done.Status)
	assert.Equal(t, "L1", done.LedgerID)
	assert.Equal(t, 1, f.wallet.applied, "the money moved once")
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
	assert.Equal(t, apierr.CodeRequestClosed, code(err))
	_, err = f.svc.Reject(ctx, approver, id(t, r), "again")
	assert.Equal(t, apierr.CodeRequestClosed, code(err))
	assert.Zero(t, f.wallet.applied)

	_, err = f.svc.Reject(ctx, approver, 999999, "none")
	assert.ErrorIs(t, err, errorx.NotFoundError)
}

// A request pending again after a refused approval may still be approved,
// so only a closed one is RequestClosed.
func TestClosed(t *testing.T) {
	for status, want := range map[string]errorx.ErrorCode{
		entity.RequestApproving: apierr.CodeApprovalInProgress,
		entity.RequestPending:   apierr.CodeApprovalInProgress,
		entity.RequestApproved:  apierr.CodeRequestClosed,
		entity.RequestRejected:  apierr.CodeRequestClosed,
		entity.RequestExpired:   apierr.CodeRequestClosed,
	} {
		assert.Equal(t, want, code(closed(status)), status)
	}
}
