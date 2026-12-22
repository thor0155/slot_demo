package sessions

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"slotdemo/auth/cmd/migrate/migration"
	"slotdemo/auth/internal/config"
	"slotdemo/auth/internal/dao/loginlogd"
	"slotdemo/auth/internal/dao/recoveryd"
	"slotdemo/auth/internal/dao/resetd"
	"slotdemo/auth/internal/dao/tokend"
	"slotdemo/auth/internal/dao/userd"
	"slotdemo/auth/internal/model"
	"slotdemo/auth/internal/model/entity"
	"slotdemo/auth/internal/service/mails"
	"slotdemo/auth/internal/service/mfa"
	"slotdemo/auth/internal/service/recovery"
	"slotdemo/auth/internal/service/tokens"
	"slotdemo/auth/internal/service/totpreset"
	"slotdemo/pkg/apierr"
	"slotdemo/pkg/platform"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/security"
	"github.com/thor0155/go-framework/testenv"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var (
	mysqlEnv = testenv.MySQL{Init: func(g *gorm.DB) error {
		return gormigrate.New(g, gormigrate.DefaultOptions, migration.GetGormMigrations()).Migrate()
	}}
	redisEnv testenv.Redis
)

func TestMain(m *testing.M) {
	code := m.Run()
	mysqlEnv.Stop()
	redisEnv.Stop()
	os.Exit(code)
}

type testDB struct {
	db.MysqlDB
	g *gorm.DB
}

func (d testDB) Session() *gorm.DB { return d.g.Session(&gorm.Session{NewDB: true}) }

type testRedis struct {
	db.RedisDB
	c redis.UniversalClient
}

func (r testRedis) Client() redis.UniversalClient { return r.c }

// versions is the token version store (Redis in the service).
type versions struct {
	mu sync.Mutex
	m  map[string]uint32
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
	v.m[sub] = n
	return nil
}

// quietMailer sends nothing: the mails are the totpreset tests' business.
type quietMailer struct{ mails.Sender }

func (quietMailer) SendTOTPResetRequested(context.Context, string, string, time.Time, string) error {
	return nil
}
func (quietMailer) SendTOTPResetDone(context.Context, string, string) error { return nil }

type fixture struct {
	g        *gorm.DB
	svc      *Service
	verifier *authx.Verifier
}

const password = "Passw0rd!"

var meta = model.ClientMeta{IP: "10.0.0.2", UserAgent: "test"}

func newFixture(t *testing.T) *fixture {
	g := mysqlEnv.DB(t)
	for _, table := range []string{"login_logs", "refresh_tokens", "totp_recovery_codes", "totp_reset_requests", "users"} {
		require.NoError(t, g.Exec("DELETE FROM "+table).Error)
	}
	rc := redisEnv.Client(t)
	require.NoError(t, rc.FlushAll(context.Background()).Err())
	mysql, rdb := testDB{g: g}, testRedis{c: rc}
	cfg := &config.Config{Issuer: "test", AccessTTL: time.Minute, RefreshTTL: time.Hour, MfaTokenTTL: time.Minute,
		MaxCodeAttempts: 5, LoginMaxFailures: 5, LockDuration: time.Minute, TOTPResetWait: 72 * time.Hour}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	v := &versions{m: map[string]uint32{}}
	users := userd.NewUserDao()
	tok := tokens.NewService(cfg, authx.NewIssuer(priv, cfg.Issuer, platform.AudiencePlayer, cfg.AccessTTL), v,
		tokend.NewRefreshTokenDao(), users, mysql, zap.NewNop())
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	box, err := security.NewSecretBox(key)
	require.NoError(t, err)
	guard := mfa.NewGuard(box, rdb, cfg)
	rec := recovery.NewService(cfg, mysql, rdb, recoveryd.NewRecoveryCodeDao(), guard, quietMailer{}, zap.NewNop())
	resets := totpreset.NewService(cfg, mysql, users, resetd.NewTotpResetRequestDao(), loginlogd.NewLoginLogDao(), tok, rec, quietMailer{}, zap.NewNop())
	return &fixture{
		g:        g,
		svc:      NewService(cfg, mysql, rdb, users, loginlogd.NewLoginLogDao(), tok, guard, rec, resets, zap.NewNop()),
		verifier: authx.NewVerifier(pub, cfg.Issuer, platform.AudiencePlayer, v),
	}
}

// user is a verified player with TOTP on.
func (f *fixture) user(t *testing.T, email string) *entity.User {
	hash, err := security.HashPassword(password)
	require.NoError(t, err)
	u := &entity.User{Email: email, PasswordHash: hash, Nickname: "P", Status: entity.UserStatusActive,
		TotpEnabled: true, TotpSecretEnc: []byte("sealed")}
	require.NoError(t, f.g.Create(u).Error)
	return u
}

// request records the player's own TOTP reset, due at due.
func (f *fixture) request(t *testing.T, id uint64, due time.Time) {
	require.NoError(t, f.g.Create(&entity.TotpResetRequest{UserID: id, Status: entity.TotpResetPending, DueAt: due,
		CreatedAt: time.Now(), UpdatedAt: time.Now()}).Error)
}

func (f *fixture) reload(t *testing.T, id uint64) *entity.User {
	var u entity.User
	require.NoError(t, f.g.First(&u, id).Error)
	return &u
}

func (f *fixture) lastLog(t *testing.T, id uint64) string {
	var l entity.LoginLog
	require.NoError(t, f.g.Where("user_id = ?", id).Order("id DESC").Take(&l).Error)
	return l.Result
}

// The sign-in after the player's own request came due has no second step:
// its tokens work, TOTP is off, and the log says why.
func TestLoginCompletesDueReset(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	u := f.user(t, "gus@example.com")
	f.request(t, u.ID, time.Now().Add(-time.Minute))

	res, err := f.svc.Login(ctx, u.Email, password, meta)
	require.NoError(t, err)
	assert.False(t, res.MfaRequired)
	assert.True(t, res.TotpReset)
	require.NotNil(t, res.Tokens)
	assert.False(t, res.Tokens.User.TotpEnabled)
	// issued with the version the reset published: the token works
	claims, err := f.verifier.Verify(ctx, res.Tokens.AccessToken)
	require.NoError(t, err)
	assert.Equal(t, strconv.FormatUint(u.ID, 10), claims.Subject)
	after := f.reload(t, u.ID)
	assert.False(t, after.TotpEnabled)
	assert.Nil(t, after.TotpSecretEnc)
	assert.Greater(t, after.TokenVersion, u.TokenVersion)
	assert.Equal(t, entity.LoginResultTotpReset, f.lastLog(t, u.ID))

	// once: the next sign-in is an ordinary one without TOTP
	res, err = f.svc.Login(ctx, u.Email, password, meta)
	require.NoError(t, err)
	assert.False(t, res.TotpReset)
	assert.Equal(t, entity.LoginResultSuccess, f.lastLog(t, u.ID))
}

// Before it is due the sign-in still needs the second step, and says when.
func TestLoginPendingReset(t *testing.T) {
	f := newFixture(t)
	u := f.user(t, "hana@example.com")
	due := time.Now().Add(time.Hour)
	f.request(t, u.ID, due)

	res, err := f.svc.Login(context.Background(), u.Email, password, meta)
	require.NoError(t, err)
	assert.True(t, res.MfaRequired)
	assert.NotEmpty(t, res.MfaToken)
	assert.Nil(t, res.Tokens)
	require.NotNil(t, res.TotpResetDueAt)
	assert.WithinDuration(t, due, *res.TotpResetDueAt, time.Second)
	assert.True(t, f.reload(t, u.ID).TotpEnabled)
}

// A due request takes effect only at a sign-in that would pass the
// password step: not with a wrong password, not for a banned account.
func TestLoginDueResetNeedsASignIn(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	u := f.user(t, "ivo@example.com")
	f.request(t, u.ID, time.Now().Add(-time.Minute))

	_, err := f.svc.Login(ctx, u.Email, "wrong-password", meta)
	assert.ErrorIs(t, err, apierr.InvalidCredentialsError)
	assert.True(t, f.reload(t, u.ID).TotpEnabled)

	require.NoError(t, f.g.Model(&entity.User{}).Where("id = ?", u.ID).Update("status", entity.UserStatusBanned).Error)
	_, err = f.svc.Login(ctx, u.Email, password, meta)
	assert.ErrorIs(t, err, apierr.AccountBannedError)
	assert.True(t, f.reload(t, u.ID).TotpEnabled)
}

// The request is made at the second step, with the sign-in's mfa_token.
func TestRequestTOTPReset(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	u := f.user(t, "jas@example.com")

	_, err := f.svc.RequestTOTPReset(ctx, "no-such-token", meta)
	assert.ErrorIs(t, err, errorx.InvalidTokenError)

	res, err := f.svc.Login(ctx, u.Email, password, meta)
	require.NoError(t, err)
	p, err := f.svc.RequestTOTPReset(ctx, res.MfaToken, meta)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(72*time.Hour), p.DueAt, time.Minute)
	res, err = f.svc.Login(ctx, u.Email, password, meta)
	require.NoError(t, err)
	require.NotNil(t, res.TotpResetDueAt)
	assert.WithinDuration(t, p.DueAt, *res.TotpResetDueAt, time.Second)
}
