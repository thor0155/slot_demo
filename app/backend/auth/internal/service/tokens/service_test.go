package tokens

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"testing"
	"time"

	"slotdemo/auth/cmd/migrate/migration"
	"slotdemo/auth/internal/config"
	"slotdemo/auth/internal/dao/tokend"
	"slotdemo/auth/internal/dao/userd"
	"slotdemo/auth/internal/model"
	"slotdemo/auth/internal/model/entity"
	"slotdemo/pkg/platform"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/authx"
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
type versions map[string]uint32

func (v versions) GetVersion(_ context.Context, sub string) (uint32, bool, error) {
	n, ok := v[sub]
	return n, ok, nil
}

func (v versions) SetVersion(_ context.Context, sub string, n uint32) error {
	v[sub] = n
	return nil
}

var meta = model.ClientMeta{IP: "10.0.0.2", UserAgent: "test"}

type fixture struct {
	g    *gorm.DB
	svc  *Service
	user *entity.User
}

func newFixture(t *testing.T, refreshTTL, sessionMaxAge time.Duration) *fixture {
	g := mysqlEnv.DB(t)
	for _, table := range []string{"refresh_tokens", "users"} {
		require.NoError(t, g.Exec("DELETE FROM "+table).Error)
	}
	cfg := &config.Config{Issuer: "test", AccessTTL: time.Minute, RefreshTTL: refreshTTL, SessionMaxAge: sessionMaxAge}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	svc := NewService(cfg, authx.NewIssuer(priv, cfg.Issuer, platform.AudiencePlayer, cfg.AccessTTL), versions{},
		tokend.NewRefreshTokenDao(), userd.NewUserDao(), testDB{g: g}, zap.NewNop())
	u := &entity.User{Email: "ann@example.com", PasswordHash: "x", Nickname: "A", Status: entity.UserStatusActive}
	require.NoError(t, g.Create(u).Error)
	return &fixture{g: g, svc: svc, user: u}
}

func (f *fixture) issue(t *testing.T) string {
	pair, err := f.svc.Issue(context.Background(), f.g, f.user, meta)
	require.NoError(t, err)
	return pair.RefreshToken
}

func (f *fixture) row(t *testing.T, raw string) *entity.RefreshToken {
	var r entity.RefreshToken
	require.NoError(t, f.g.Where("token_hash = ?", hashToken(raw)).Take(&r).Error)
	return &r
}

// Each refresh starts the idle limit again, but the session's end stays
// where the sign-in put it.
func TestRefreshKeepsTheSessionEnd(t *testing.T) {
	f := newFixture(t, time.Hour, 24*time.Hour)
	first := f.issue(t)
	r1 := f.row(t, first)
	require.NotNil(t, r1.SessionExpiresAt)
	assert.WithinDuration(t, time.Now().Add(24*time.Hour), *r1.SessionExpiresAt, 5*time.Second)
	assert.WithinDuration(t, time.Now().Add(time.Hour), r1.ExpiresAt, 5*time.Second)

	pair, err := f.svc.Refresh(context.Background(), first, meta)
	require.NoError(t, err)
	r2 := f.row(t, pair.RefreshToken)
	require.NotNil(t, r2.SessionExpiresAt)
	assert.True(t, r1.SessionExpiresAt.Equal(*r2.SessionExpiresAt), "the session's end moved")
	assert.WithinDuration(t, time.Now().Add(time.Hour), r2.ExpiresAt, 5*time.Second)
}

// A sign-in near its end: the rotated token expires with the session, not
// RefreshTTL later, and refreshing after the end fails.
func TestRefreshEndsWithTheSession(t *testing.T) {
	f := newFixture(t, time.Hour, 24*time.Hour)
	first := f.issue(t)
	end := time.Now().Add(1500 * time.Millisecond)
	require.NoError(t, f.g.Model(&entity.RefreshToken{}).Where("token_hash = ?", hashToken(first)).
		Update("session_expires_at", end).Error)

	pair, err := f.svc.Refresh(context.Background(), first, meta)
	require.NoError(t, err)
	assert.WithinDuration(t, end, f.row(t, pair.RefreshToken).ExpiresAt, time.Millisecond)

	time.Sleep(time.Until(end) + 100*time.Millisecond)
	_, err = f.svc.Refresh(context.Background(), pair.RefreshToken, meta)
	assert.ErrorIs(t, err, errorx.InvalidTokenError)
}

// A row whose expiry outlives its session (written before the limit, say):
// the session's end still stops the refresh.
func TestRefreshChecksTheSessionEnd(t *testing.T) {
	f := newFixture(t, time.Hour, 24*time.Hour)
	first := f.issue(t)
	require.NoError(t, f.g.Model(&entity.RefreshToken{}).Where("token_hash = ?", hashToken(first)).
		Update("session_expires_at", time.Now().Add(-time.Minute)).Error)
	_, err := f.svc.Refresh(context.Background(), first, meta)
	assert.ErrorIs(t, err, errorx.InvalidTokenError)
}

// A first token's idle limit never passes the session's end either.
func TestIssueShorterSessionThanIdleLimit(t *testing.T) {
	f := newFixture(t, time.Hour, 30*time.Minute)
	r := f.row(t, f.issue(t))
	require.NotNil(t, r.SessionExpiresAt)
	assert.True(t, r.ExpiresAt.Equal(*r.SessionExpiresAt))
}

// SessionMaxAge 0: no end, only the idle limit.
func TestNoSessionLimit(t *testing.T) {
	f := newFixture(t, time.Hour, 0)
	first := f.issue(t)
	assert.Nil(t, f.row(t, first).SessionExpiresAt)
	pair, err := f.svc.Refresh(context.Background(), first, meta)
	require.NoError(t, err)
	r := f.row(t, pair.RefreshToken)
	assert.Nil(t, r.SessionExpiresAt)
	assert.WithinDuration(t, time.Now().Add(time.Hour), r.ExpiresAt, 5*time.Second)
}
