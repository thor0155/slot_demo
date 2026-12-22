package totpreset

import (
	"context"
	"errors"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"slotdemo/auth/cmd/migrate/migration"
	"slotdemo/auth/internal/config"
	"slotdemo/auth/internal/dao/loginlogd"
	"slotdemo/auth/internal/dao/resetd"
	"slotdemo/auth/internal/dao/tokend"
	"slotdemo/auth/internal/dao/userd"
	"slotdemo/auth/internal/model"
	"slotdemo/auth/internal/model/entity"
	"slotdemo/auth/internal/service/mails"
	"slotdemo/auth/internal/service/tokens"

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

// versions is the token version store (Redis in the service).
type versions struct {
	mu   sync.Mutex
	m    map[string]uint32
	down bool // Redis unreachable
}

func (v *versions) GetVersion(_ context.Context, sub string) (uint32, bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	n, ok := v.m[sub]
	return n, ok, nil
}

func (v *versions) SetVersion(_ context.Context, sub string, n uint32) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.down {
		return errors.New("redis down")
	}
	v.m[sub] = n
	return nil
}

type fakeRecovery struct {
	mu              sync.Mutex
	cleared, closed []uint64
}

func (r *fakeRecovery) Clear(_ *gorm.DB, id uint64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cleared = append(r.cleared, id)
	return nil
}

func (r *fakeRecovery) CloseReenroll(_ context.Context, id uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = append(r.closed, id)
}

// fakeMailer records the reset mails by kind.
type fakeMailer struct {
	mails.Sender
	mu   sync.Mutex
	sent []string
	due  time.Time
}

func (m *fakeMailer) record(kind string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, kind)
}

func (m *fakeMailer) SendTOTPResetRequested(_ context.Context, _, _ string, due time.Time, _ string) error {
	m.due = due
	m.record("requested")
	return nil
}

func (m *fakeMailer) SendTOTPResetCancelled(context.Context, string, string) error {
	m.record("cancelled")
	return nil
}

func (m *fakeMailer) SendTOTPResetDone(context.Context, string, string) error {
	m.record("done")
	return nil
}

type fixture struct {
	g        *gorm.DB
	svc      *Service
	versions *versions
	recovery *fakeRecovery
	mailer   *fakeMailer
	clock    time.Time
}

const wait = 72 * time.Hour

func newFixture(t *testing.T) *fixture {
	g := mysqlEnv.DB(t)
	for _, table := range []string{"login_logs", "totp_reset_requests", "refresh_tokens", "users"} {
		require.NoError(t, g.Exec("DELETE FROM "+table).Error)
	}
	mysql := testDB{g: g}
	v := &versions{m: map[string]uint32{}}
	tok := tokens.NewService(nil, nil, v, tokend.NewRefreshTokenDao(), userd.NewUserDao(), mysql, zap.NewNop())
	f := &fixture{g: g, versions: v, recovery: &fakeRecovery{}, mailer: &fakeMailer{}, clock: time.Now()}
	f.svc = NewService(&config.Config{TOTPResetWait: wait}, mysql, userd.NewUserDao(), resetd.NewTotpResetRequestDao(),
		loginlogd.NewLoginLogDao(), tok, f.recovery, f.mailer, zap.NewNop())
	f.svc.now = func() time.Time { return f.clock }
	return f
}

// user is a verified player with TOTP on.
func (f *fixture) user(t *testing.T, email string) *entity.User {
	u := &entity.User{Email: email, PasswordHash: "x", Nickname: "P", Status: entity.UserStatusActive,
		TotpEnabled: true, TotpSecretEnc: []byte("sealed")}
	require.NoError(t, f.g.Create(u).Error)
	return u
}

func (f *fixture) reload(t *testing.T, id uint64) *entity.User {
	var u entity.User
	require.NoError(t, f.g.First(&u, id).Error)
	return &u
}

func (f *fixture) status(t *testing.T, id uint64) []string {
	var s []string
	require.NoError(t, f.g.Model(&entity.TotpResetRequest{}).Where("user_id = ?", id).Order("id").Pluck("status", &s).Error)
	return s
}

var meta = model.ClientMeta{IP: "10.0.0.1"}

func TestRequestWaitsAndCompletes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	u := f.user(t, "ana@example.com")

	p, err := f.svc.Request(ctx, u.ID, meta)
	require.NoError(t, err)
	assert.WithinDuration(t, f.clock.Add(wait), p.DueAt, time.Second)
	assert.Equal(t, []string{"requested"}, f.mailer.sent)

	// asking again: the same request, no second mail, the time does not move
	f.clock = f.clock.Add(time.Hour)
	again, err := f.svc.Request(ctx, u.ID, meta)
	require.NoError(t, err)
	assert.WithinDuration(t, p.DueAt, again.DueAt, time.Second)
	assert.Len(t, f.mailer.sent, 1)
	due, err := f.svc.DueAt(ctx, u.ID)
	require.NoError(t, err)
	require.NotNil(t, due)

	// before the wait is over a sign-in changes nothing
	got, done, err := f.svc.CompleteDue(ctx, u, meta)
	require.NoError(t, err)
	assert.False(t, done)
	assert.True(t, got.TotpEnabled)

	// after it, TOTP goes as when support resets it
	f.clock = p.DueAt.Add(time.Minute)
	got, done, err = f.svc.CompleteDue(ctx, u, meta)
	require.NoError(t, err)
	assert.True(t, done)
	assert.False(t, got.TotpEnabled)
	after := f.reload(t, u.ID)
	assert.False(t, after.TotpEnabled)
	assert.Nil(t, after.TotpSecretEnc)
	assert.Equal(t, after.TokenVersion, got.TokenVersion, "answers the player as they are now")
	v, ok, _ := f.versions.GetVersion(ctx, strconv.FormatUint(u.ID, 10))
	assert.True(t, ok, "every session ends")
	assert.Equal(t, after.TokenVersion, v)
	assert.Equal(t, []uint64{u.ID}, f.recovery.cleared)
	assert.Equal(t, []uint64{u.ID}, f.recovery.closed)
	assert.Equal(t, []string{"requested", "done"}, f.mailer.sent)
	assert.Equal(t, []string{entity.TotpResetDone}, f.status(t, u.ID))
	assert.Equal(t, []string{entity.LoginResultTotpReset}, f.logs(t, u.ID), "logged with the reset")

	// nothing pending any more
	due, err = f.svc.DueAt(ctx, u.ID)
	require.NoError(t, err)
	assert.Nil(t, due)
	_, done, err = f.svc.CompleteDue(ctx, after, meta)
	require.NoError(t, err)
	assert.False(t, done)
}

func TestCancel(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	u := f.user(t, "ben@example.com")
	p, err := f.svc.Request(ctx, u.ID, meta)
	require.NoError(t, err)

	require.NoError(t, f.svc.Cancel(ctx, u))
	assert.Equal(t, []string{"requested", "cancelled"}, f.mailer.sent)
	assert.Equal(t, []string{entity.TotpResetCancelled}, f.status(t, u.ID))
	err = f.svc.Cancel(ctx, u)
	assert.Equal(t, errorx.ErrorCodeConflict, errorx.GetCode(err), "nothing to cancel: %v", err)

	// a cancelled request never comes due
	f.clock = p.DueAt.Add(time.Hour)
	_, done, err := f.svc.CompleteDue(ctx, u, meta)
	require.NoError(t, err)
	assert.False(t, done)
	assert.True(t, f.reload(t, u.ID).TotpEnabled)

	// a new request starts the wait again
	again, err := f.svc.Request(ctx, u.ID, meta)
	require.NoError(t, err)
	assert.WithinDuration(t, f.clock.Add(wait), again.DueAt, time.Second)
}

func TestEnd(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	u := f.user(t, "cy@example.com")
	_, err := f.svc.Request(ctx, u.ID, meta)
	require.NoError(t, err)
	ended, err := f.svc.End(f.g, u.ID)
	require.NoError(t, err)
	assert.True(t, ended)
	assert.Equal(t, []string{"requested"}, f.mailer.sent, "no mail")
	ended, err = f.svc.End(f.g, u.ID)
	require.NoError(t, err)
	assert.False(t, ended)
}

func TestRequestNeedsTOTP(t *testing.T) {
	f := newFixture(t)
	u := f.user(t, "dee@example.com")
	require.NoError(t, f.g.Model(u).Updates(map[string]any{"totp_enabled": false, "totp_secret_enc": nil}).Error)
	_, err := f.svc.Request(context.Background(), u.ID, meta)
	assert.ErrorIs(t, err, errorx.InvalidTokenError)
	assert.Empty(t, f.mailer.sent)
}

// Two sign-ins at the moment the request comes due: one resets, one mail.
func TestCompleteDueRace(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	u := f.user(t, "eve@example.com")
	p, err := f.svc.Request(ctx, u.ID, meta)
	require.NoError(t, err)
	f.clock = p.DueAt.Add(time.Minute)

	var wg sync.WaitGroup
	done := make([]bool, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, done[i], errs[i] = f.svc.CompleteDue(ctx, u, meta)
		}()
	}
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	assert.ElementsMatch(t, []bool{true, false}, done)
	assert.Equal(t, []string{"requested", "done"}, f.mailer.sent)
}

// Taking a request done is for that request only, still pending and due: a
// sign-in that read a due request just before it was cancelled and a new
// one asked for cannot take the new one, which waits its full time.
func TestFinishOnlyTheDueRequest(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	u := f.user(t, "fay@example.com")
	first, err := f.svc.Request(ctx, u.ID, meta)
	require.NoError(t, err)
	r1, err := f.svc.requests.Pending(f.g, u.ID)
	require.NoError(t, err)
	require.NoError(t, f.svc.Cancel(ctx, u))
	f.clock = first.DueAt.Add(time.Minute)
	second, err := f.svc.Request(ctx, u.ID, meta)
	require.NoError(t, err)
	r2, err := f.svc.requests.Pending(f.g, u.ID)
	require.NoError(t, err)

	done, err := f.svc.requests.Finish(f.g, r1.ID, f.clock)
	require.NoError(t, err)
	assert.False(t, done, "the cancelled one")
	done, err = f.svc.requests.Finish(f.g, r2.ID, f.clock)
	require.NoError(t, err)
	assert.False(t, done, "the new one, not due")
	done, err = f.svc.requests.Finish(f.g, r2.ID, second.DueAt)
	require.NoError(t, err)
	assert.True(t, done)
}

func (f *fixture) logs(t *testing.T, id uint64) []string {
	var r []string
	require.NoError(t, f.g.Model(&entity.LoginLog{}).Where("user_id = ?", id).Order("id").Pluck("result", &r).Error)
	return r
}

// Once the reset has committed, a failure after it (Redis down, say) does
// not make it a reset that did not happen: the sign-in goes on with the
// player as they are now, and the log and the mail are there.
func TestCompleteDueAfterCommitFailure(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	u := f.user(t, "gil@example.com")
	p, err := f.svc.Request(ctx, u.ID, meta)
	require.NoError(t, err)
	f.clock = p.DueAt.Add(time.Minute)
	f.versions.down = true

	got, done, err := f.svc.CompleteDue(ctx, u, meta)
	require.NoError(t, err)
	assert.True(t, done)
	assert.False(t, got.TotpEnabled)
	assert.Equal(t, f.reload(t, u.ID).TokenVersion, got.TokenVersion, "the new version, for the sign-in's tokens")
	assert.Equal(t, []string{entity.LoginResultTotpReset}, f.logs(t, u.ID))
	assert.Equal(t, []string{"requested", "done"}, f.mailer.sent)
}
