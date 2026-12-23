package handler_test

import (
	"context"
	"net"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"slotdemo/auth/cmd/migrate/migration"
	"slotdemo/auth/internal/dao/loginlogd"
	"slotdemo/auth/internal/dao/resetd"
	"slotdemo/auth/internal/dao/tokend"
	"slotdemo/auth/internal/dao/userd"
	"slotdemo/auth/internal/handler"
	"slotdemo/auth/internal/model/entity"
	"slotdemo/auth/internal/service/infra"
	"slotdemo/auth/internal/service/members"
	"slotdemo/auth/internal/service/tokens"
	authv1 "slotdemo/pkg/pb/slotdemo/auth/v1"
	commonv1 "slotdemo/pkg/pb/slotdemo/common/v1"
	"slotdemo/pkg/pbx"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/grpcserver"
	"github.com/thor0155/go-framework/grpcx"
	"github.com/thor0155/go-framework/testenv"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/test/bufconn"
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

// testDB serves the container's connection as the service's MysqlDB.
type testDB struct {
	db.MysqlDB
	g *gorm.DB
}

func (d testDB) Session() *gorm.DB { return d.g.Session(&gorm.Session{NewDB: true}) }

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

const token = "internal-token"

// fakeRecovery records what a TOTP reset asks of the recovery codes.
type fakeRecovery struct {
	mu                      sync.Mutex
	cleared, closed, mailed []uint64
	onClose                 func() // runs as the window is closed, after the commit
	onMail                  func() // runs as the member is mailed
}

func (r *fakeRecovery) Clear(_ *gorm.DB, id uint64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cleared = append(r.cleared, id)
	return nil
}

func (r *fakeRecovery) CloseReenroll(_ context.Context, id uint64) {
	if r.onClose != nil {
		r.onClose()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = append(r.closed, id)
}

// NotifyReset mails only under a live context, as the SMTP mailer does.
func (r *fakeRecovery) NotifyReset(ctx context.Context, u *entity.User) {
	if r.onMail != nil {
		r.onMail()
	}
	if ctx.Err() != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mailed = append(r.mailed, u.ID)
}

type fixture struct {
	g        *gorm.DB
	users    authv1.UserServiceClient
	versions *versions
	recovery *fakeRecovery
	members  *members.Service
	dial     func(...grpc.DialOption) *grpcx.ClientConn
}

// newFixture serves UserService, as the auth server does, on an in-memory
// listener over an emptied database.
func newFixture(t *testing.T) *fixture {
	g := mysqlEnv.DB(t)
	for _, table := range []string{"login_logs", "refresh_tokens", "totp_resets", "totp_reset_requests", "users"} {
		require.NoError(t, g.Exec("DELETE FROM "+table).Error)
	}
	mysql := testDB{g: g}
	v := &versions{m: map[string]uint32{}}
	tok := tokens.NewService(nil, nil, v, tokend.NewRefreshTokenDao(), userd.NewUserDao(), mysql, zap.NewNop())
	rec := &fakeRecovery{}
	m := members.NewService(mysql, userd.NewUserDao(), loginlogd.NewLoginLogDao(), tok, rec, resetd.NewTotpResetDao(), resetd.NewTotpResetRequestDao())
	srv, err := grpcserver.New(&grpcserver.GrpcServerConfig{}, handler.ProvideGrpcServices(handler.NewUsersServer(m)),
		handler.ProvideGrpcInterceptors(infra.InternalToken(token)), nil, nil, zaptest.NewLogger(t)) // nil: no metrics, no tracing
	require.NoError(t, err)
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.Server().Serve(lis) }()
	t.Cleanup(srv.Server().Stop)
	f := &fixture{g: g, versions: v, recovery: rec, members: m}
	f.dial = func(opts ...grpc.DialOption) *grpcx.ClientConn {
		opts = append([]grpc.DialOption{grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		})}, opts...)
		cc, err := grpcx.Dial("auth", "passthrough:///bufnet", 5*time.Second, opts...)
		require.NoError(t, err)
		t.Cleanup(func() { _ = cc.Close(context.Background()) })
		return cc
	}
	f.users = authv1.NewUserServiceClient(f.dial(grpcx.WithInternalToken(token)))
	return f
}

func (f *fixture) user(t *testing.T, email, nick, status string) uint64 {
	u := &entity.User{Email: email, PasswordHash: "x", Nickname: nick, Status: status}
	require.NoError(t, f.g.Create(u).Error)
	return u.ID
}

func refusal(t *testing.T, err error) *grpcx.Refused {
	t.Helper()
	r, ok := grpcx.AsRefused(err)
	require.True(t, ok, "want a refusal, got %v", err)
	return r
}

func TestListUsers(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	alice := f.user(t, "alice@example.com", "Alice", entity.UserStatusActive)
	bob := f.user(t, "bob@example.com", "Bob", entity.UserStatusBanned)
	f.user(t, "carol@example.com", "Carol", entity.UserStatusPending)

	all, err := f.users.ListUsers(ctx, &authv1.ListUsersRequest{})
	require.NoError(t, err)
	assert.Len(t, all.GetUsers(), 3)
	assert.EqualValues(t, 3, all.GetPage().GetTotal())
	assert.EqualValues(t, 1, all.GetPage().GetPage())
	assert.EqualValues(t, 20, all.GetPage().GetSize())

	byKeyword, err := f.users.ListUsers(ctx, &authv1.ListUsersRequest{Keyword: "alice"})
	require.NoError(t, err)
	require.Len(t, byKeyword.GetUsers(), 1)
	u := byKeyword.GetUsers()[0]
	assert.Equal(t, alice, u.GetId())
	assert.Equal(t, "Alice", u.GetNickname())
	assert.Equal(t, authv1.UserStatus_USER_STATUS_ACTIVE, u.GetStatus())
	assert.NotNil(t, u.GetCreatedAt())
	assert.Nil(t, u.GetLastLoginAt(), "never signed in")

	banned, err := f.users.ListUsers(ctx, &authv1.ListUsersRequest{Status: authv1.UserStatus_USER_STATUS_BANNED})
	require.NoError(t, err)
	require.Len(t, banned.GetUsers(), 1)
	assert.Equal(t, bob, banned.GetUsers()[0].GetId())

	byIDs, err := f.users.ListUsers(ctx, &authv1.ListUsersRequest{Ids: []uint64{999999999, bob}})
	require.NoError(t, err)
	require.Len(t, byIDs.GetUsers(), 1)
	assert.Equal(t, bob, byIDs.GetUsers()[0].GetId())

	paged, err := f.users.ListUsers(ctx, &authv1.ListUsersRequest{Page: pbx.Request(2, 2)})
	require.NoError(t, err)
	assert.Len(t, paged.GetUsers(), 1)
	assert.EqualValues(t, 3, paged.GetPage().GetTotal())
}

func TestListUsersRules(t *testing.T) {
	f := newFixture(t)
	ids := make([]uint64, 101)
	for i := range ids {
		ids[i] = uint64(i + 1)
	}
	for name, req := range map[string]*authv1.ListUsersRequest{
		"id 0":           {Ids: []uint64{1, 0}},
		"101 ids":        {Ids: ids},
		"size over 100":  {Page: &commonv1.PageRequest{Page: 1, Size: 101}},
		"unknown status": {Status: authv1.UserStatus(9)},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.users.ListUsers(context.Background(), req)
			r := refusal(t, err)
			assert.Equal(t, codes.InvalidArgument, r.Status)
			assert.Equal(t, errorx.ErrorCodeInvalidRequest, r.ErrorCode)
		})
	}
}

func TestGetUser(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := f.user(t, "dave@example.com", "Dave", entity.UserStatusActive)
	require.NoError(t, f.g.Create(&entity.LoginLog{UserID: id, IP: "203.0.113.9", UserAgent: "test", Result: "success"}).Error)

	res, err := f.users.GetUser(ctx, &authv1.GetUserRequest{Id: id})
	require.NoError(t, err)
	d := res.GetUser()
	assert.Equal(t, id, d.GetUser().GetId())
	assert.Equal(t, "dave@example.com", d.GetUser().GetEmail())
	require.Len(t, d.GetRecentLogins(), 1)
	assert.Equal(t, "203.0.113.9", d.GetRecentLogins()[0].GetIp())
	assert.Equal(t, "success", d.GetRecentLogins()[0].GetResult())
	assert.Nil(t, d.GetLockedUntil())

	_, err = f.users.GetUser(ctx, &authv1.GetUserRequest{Id: id + 1000})
	r := refusal(t, err)
	assert.Equal(t, codes.NotFound, r.Status)
	assert.Equal(t, errorx.ErrorCodeNotFound, r.ErrorCode)

	_, err = f.users.GetUser(ctx, &authv1.GetUserRequest{})
	assert.Equal(t, codes.InvalidArgument, refusal(t, err).Status)
}

func TestSetUserStatus(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := f.user(t, "erin@example.com", "Erin", entity.UserStatusActive)

	res, err := f.users.SetUserStatus(ctx, &authv1.SetUserStatusRequest{Id: id, Status: authv1.UserStatus_USER_STATUS_BANNED})
	require.NoError(t, err)
	assert.Equal(t, authv1.UserStatus_USER_STATUS_BANNED, res.GetUser().GetStatus())
	v, ok, _ := f.versions.GetVersion(ctx, strconv.FormatUint(id, 10))
	assert.True(t, ok, "a ban publishes the new token version")
	assert.EqualValues(t, 1, v)

	res, err = f.users.SetUserStatus(ctx, &authv1.SetUserStatusRequest{Id: id, Status: authv1.UserStatus_USER_STATUS_ACTIVE})
	require.NoError(t, err)
	assert.Equal(t, authv1.UserStatus_USER_STATUS_ACTIVE, res.GetUser().GetStatus())

	pending := f.user(t, "frank@example.com", "Frank", entity.UserStatusPending)
	_, err = f.users.SetUserStatus(ctx, &authv1.SetUserStatusRequest{Id: pending, Status: authv1.UserStatus_USER_STATUS_BANNED})
	r := refusal(t, err)
	assert.Equal(t, codes.FailedPrecondition, r.Status)
	assert.Equal(t, errorx.ErrorCodeConflict, r.ErrorCode)

	_, err = f.users.SetUserStatus(ctx, &authv1.SetUserStatusRequest{Id: id, Status: authv1.UserStatus_USER_STATUS_PENDING})
	assert.Equal(t, codes.InvalidArgument, refusal(t, err).Status, "only ACTIVE or BANNED")

	_, err = f.users.SetUserStatus(ctx, &authv1.SetUserStatusRequest{Id: id + 1000, Status: authv1.UserStatus_USER_STATUS_BANNED})
	assert.Equal(t, codes.NotFound, refusal(t, err).Status)
}

func TestResetUserTotp(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := f.user(t, "gina@example.com", "Gina", entity.UserStatusActive)
	require.NoError(t, f.g.Model(&entity.User{}).Where("id = ?", id).
		Updates(map[string]any{"totp_enabled": true, "totp_secret_enc": []byte("sealed")}).Error)

	// the player's own pending reset is moot after support's
	require.NoError(t, f.g.Create(&entity.TotpResetRequest{UserID: id, Status: entity.TotpResetPending,
		DueAt: time.Now().Add(time.Hour), CreatedAt: time.Now(), UpdatedAt: time.Now()}).Error)
	res, err := f.users.ResetUserTotp(ctx, &authv1.ResetUserTotpRequest{Id: id, IdempotencyKey: "reset-key-1"})
	require.NoError(t, err)
	assert.False(t, res.GetUser().GetTotpEnabled())
	assert.False(t, res.GetReplayed())
	var u entity.User
	require.NoError(t, f.g.First(&u, id).Error)
	assert.False(t, u.TotpEnabled)
	assert.Nil(t, u.TotpSecretEnc, "the secret is gone")
	v, ok, _ := f.versions.GetVersion(ctx, strconv.FormatUint(id, 10))
	assert.True(t, ok, "a reset ends every session")
	assert.EqualValues(t, 1, v)
	assert.Equal(t, []uint64{id}, f.recovery.cleared, "recovery codes cleared")
	assert.Equal(t, []uint64{id}, f.recovery.closed, "re-enroll window closed")
	assert.Equal(t, []uint64{id}, f.recovery.mailed, "the member is mailed")
	var status string
	require.NoError(t, f.g.Model(&entity.TotpResetRequest{}).Where("user_id = ?", id).Pluck("status", &status).Error)
	assert.Equal(t, entity.TotpResetCancelled, status, "the player's own request ends")

	// a retry with the key (its answer lost, say) finds the reset: the
	// member again, the token version published again, no second mail
	require.NoError(t, f.versions.SetVersion(ctx, strconv.FormatUint(id, 10), 0))
	res, err = f.users.ResetUserTotp(ctx, &authv1.ResetUserTotpRequest{Id: id, IdempotencyKey: "reset-key-1"})
	require.NoError(t, err)
	assert.True(t, res.GetReplayed())
	assert.False(t, res.GetUser().GetTotpEnabled())
	v, _, _ = f.versions.GetVersion(ctx, strconv.FormatUint(id, 10))
	assert.EqualValues(t, 1, v, "published again")
	assert.Len(t, f.recovery.mailed, 1)

	// the key of this reset is not another member's
	other := f.user(t, "hal@example.com", "Hal", entity.UserStatusActive)
	_, err = f.users.ResetUserTotp(ctx, &authv1.ResetUserTotpRequest{Id: other, IdempotencyKey: "reset-key-1"})
	assert.Equal(t, codes.InvalidArgument, refusal(t, err).Status)

	// TOTP is off now: a new reset finds nothing to do
	_, err = f.users.ResetUserTotp(ctx, &authv1.ResetUserTotpRequest{Id: id, IdempotencyKey: "reset-key-2"})
	r := refusal(t, err)
	assert.Equal(t, codes.FailedPrecondition, r.Status)
	assert.Equal(t, errorx.ErrorCodeConflict, r.ErrorCode)
	assert.Len(t, f.recovery.mailed, 1)
	assert.Zero(t, f.resets(t, "reset-key-2"), "a refused reset keeps no key")

	// the member turned TOTP back on: a late retry with the first key
	// replays, and does not turn the new TOTP off
	require.NoError(t, f.g.Model(&entity.User{}).Where("id = ?", id).
		Updates(map[string]any{"totp_enabled": true, "totp_secret_enc": []byte("new")}).Error)
	res, err = f.users.ResetUserTotp(ctx, &authv1.ResetUserTotpRequest{Id: id, IdempotencyKey: "reset-key-1"})
	require.NoError(t, err)
	assert.True(t, res.GetReplayed())
	assert.True(t, res.GetUser().GetTotpEnabled(), "the new TOTP stays")
	assert.Len(t, f.recovery.cleared, 1)
	assert.Len(t, f.recovery.mailed, 1)

	_, err = f.users.ResetUserTotp(ctx, &authv1.ResetUserTotpRequest{Id: id + 1000, IdempotencyKey: "reset-key-3"})
	assert.Equal(t, codes.NotFound, refusal(t, err).Status)
	_, err = f.users.ResetUserTotp(ctx, &authv1.ResetUserTotpRequest{Id: id})
	assert.Equal(t, codes.InvalidArgument, refusal(t, err).Status, "a key is required")
}

// A caller that gives up after the commit (admin's request cancelled) still
// gets the member mailed and signed out, and the key kept for its retry.
func TestResetUserTotpAfterCancel(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "ivy@example.com", "Ivy", entity.UserStatusActive)
	require.NoError(t, f.g.Model(&entity.User{}).Where("id = ?", id).
		Updates(map[string]any{"totp_enabled": true, "totp_secret_enc": []byte("sealed")}).Error)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.recovery.onClose = cancel

	view, replayed, err := f.members.ResetTOTP(ctx, id, "reset-key-cancel")
	require.NoError(t, err)
	assert.False(t, replayed)
	assert.False(t, view.TotpEnabled)
	assert.Equal(t, []uint64{id}, f.recovery.mailed, "mailed after the cancel")
	v, ok, _ := f.versions.GetVersion(context.Background(), strconv.FormatUint(id, 10))
	assert.True(t, ok, "published after the cancel")
	assert.EqualValues(t, 1, v)
	assert.EqualValues(t, 1, f.resets(t, "reset-key-cancel"))
}

// The mail comes after the sign-out: a slow mail server cannot keep the
// member signed in.
func TestResetUserTotpMailLast(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "kim@example.com", "Kim", entity.UserStatusActive)
	require.NoError(t, f.g.Model(&entity.User{}).Where("id = ?", id).
		Updates(map[string]any{"totp_enabled": true, "totp_secret_enc": []byte("sealed")}).Error)
	var published, closed bool
	f.recovery.onMail = func() {
		_, published, _ = f.versions.GetVersion(context.Background(), strconv.FormatUint(id, 10))
		closed = len(f.recovery.closed) == 1
	}
	_, _, err := f.members.ResetTOTP(context.Background(), id, "reset-key-mail")
	require.NoError(t, err)
	assert.True(t, published, "signed out before the mail")
	assert.True(t, closed, "window closed before the mail")
	assert.Equal(t, []uint64{id}, f.recovery.mailed)
}

// Two requests with the same key at once (a retry while the first still
// waits): one resets, the other finds its key and replays.
func TestResetUserTotpRace(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "jo@example.com", "Jo", entity.UserStatusActive)
	require.NoError(t, f.g.Model(&entity.User{}).Where("id = ?", id).
		Updates(map[string]any{"totp_enabled": true, "totp_secret_enc": []byte("sealed")}).Error)
	var wg sync.WaitGroup
	replayed := make([]bool, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, replayed[i], errs[i] = f.members.ResetTOTP(context.Background(), id, "reset-key-race")
		}()
	}
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	assert.ElementsMatch(t, []bool{false, true}, replayed, "one resets, one replays")
	assert.Len(t, f.recovery.mailed, 1)
	assert.EqualValues(t, 1, f.resets(t, "reset-key-race"))
}

// resets counts the stored resets with key.
func (f *fixture) resets(t *testing.T, key string) int64 {
	var n int64
	require.NoError(t, f.g.Model(&entity.TotpReset{}).Where("idempotency_key = ?", key).Count(&n).Error)
	return n
}

func TestInternalToken(t *testing.T) {
	f := newFixture(t)
	for name, opts := range map[string][]grpc.DialOption{
		"missing": nil,
		"wrong":   {grpcx.WithInternalToken("nope")},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := authv1.NewUserServiceClient(f.dial(opts...)).ListUsers(context.Background(), &authv1.ListUsersRequest{})
			assert.Equal(t, codes.PermissionDenied, refusal(t, err).Status)
		})
	}
}
