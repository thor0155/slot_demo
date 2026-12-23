package handler_test

import (
	"context"
	"net"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"slotdemo/game/cmd/migrate/migration"
	"slotdemo/game/internal/config"
	"slotdemo/game/internal/dao/roundd"
	"slotdemo/game/internal/dao/settingd"
	"slotdemo/game/internal/handler"
	"slotdemo/game/internal/model/entity"
	"slotdemo/game/internal/protocol"
	"slotdemo/game/internal/service/infra"
	"slotdemo/game/internal/service/notify"
	"slotdemo/game/internal/service/rounds"
	"slotdemo/game/internal/service/settings"
	commonv1 "slotdemo/pkg/pb/slotdemo/common/v1"
	gamev1 "slotdemo/pkg/pb/slotdemo/game/v1"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/grpcserver"
	"github.com/thor0155/go-framework/grpcx"
	"github.com/thor0155/go-framework/realtime"
	"github.com/thor0155/go-framework/realtime/presence"
	"github.com/thor0155/go-framework/testenv"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"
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

// presenceClient is the realtime cluster: the sessions connected now, and
// what was sent to them.
type presenceClient struct {
	realtime.Client
	mu      sync.Mutex
	members []presence.Member
	kicked  map[string]string // session -> reason
}

func (c *presenceClient) GroupMembers(_ context.Context, group string) ([]presence.Member, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if group != notify.PlayersGroup {
		return nil, nil
	}
	return append([]presence.Member(nil), c.members...), nil
}

func (c *presenceClient) UserSessions(_ context.Context, identity string) ([]presence.Member, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []presence.Member
	for _, m := range c.members {
		if m.Identity == identity {
			out = append(out, m)
		}
	}
	return out, nil
}

func (c *presenceClient) SendToSession(context.Context, string, realtime.MessageType, []byte, ...realtime.SendOption) error {
	return nil
}

func (c *presenceClient) Kick(_ context.Context, sessionID, reason string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.kicked[sessionID] = reason
	return nil
}

const token = "internal-token"

type fixture struct {
	g        *gorm.DB
	presence *presenceClient
	rounds   gamev1.RoundServiceClient
	players  gamev1.PlayerServiceClient
	settings gamev1.SettingsServiceClient
	dial     func(...grpc.DialOption) *grpcx.ClientConn
}

// newFixture serves the game services, as the game server does, on an
// in-memory listener over an emptied database.
func newFixture(t *testing.T) *fixture {
	g := mysqlEnv.DB(t)
	for _, table := range []string{"rounds", "settings"} {
		require.NoError(t, g.Exec("DELETE FROM "+table).Error)
	}
	mysql := testDB{g: g}
	pc := &presenceClient{kicked: map[string]string{}}
	cfg := &config.Config{Bets: []int64{1, 2, 5}}
	srv, err := grpcserver.New(&grpcserver.GrpcServerConfig{},
		handler.ProvideGrpcServices(
			handler.NewRoundsServer(rounds.NewService(mysql, roundd.NewRoundDao())),
			handler.NewPlayersServer(notify.NewNotifier(pc, zap.NewNop())),
			handler.NewSettingsServer(settings.NewService(cfg, mysql, settingd.NewSettingDao())),
		),
		handler.ProvideGrpcInterceptors(infra.InternalToken(token)), nil, nil, zaptest.NewLogger(t)) // nil: no metrics, no tracing
	require.NoError(t, err)
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.Server().Serve(lis) }()
	t.Cleanup(srv.Server().Stop)
	f := &fixture{g: g, presence: pc}
	f.dial = func(opts ...grpc.DialOption) *grpcx.ClientConn {
		opts = append([]grpc.DialOption{grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		})}, opts...)
		cc, err := grpcx.Dial("game", "passthrough:///bufnet", 5*time.Second, opts...)
		require.NoError(t, err)
		t.Cleanup(func() { _ = cc.Close(context.Background()) })
		return cc
	}
	cc := f.dial(grpcx.WithInternalToken(token))
	f.rounds = gamev1.NewRoundServiceClient(cc)
	f.players = gamev1.NewPlayerServiceClient(cc)
	f.settings = gamev1.NewSettingsServiceClient(cc)
	return f
}

var base = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// round stores a round of user created at base+at.
func (f *fixture) round(t *testing.T, user uint64, game, status string, bet, win int64, at time.Duration) uint64 {
	r := &entity.Round{UserID: user, GameCode: game, Status: status, Bet: bet, Win: win, BalanceAfter: 1000 - bet + win,
		ReqID: strconv.FormatInt(time.Now().UnixNano(), 10), RoundRef: strconv.FormatInt(time.Now().UnixNano(), 36),
		Result: `{"reels":[[1,2,3]]}`, CreatedAt: base.Add(at), UpdatedAt: base.Add(at)}
	require.NoError(t, f.g.Create(r).Error)
	return r.ID
}

func refusal(t *testing.T, err error) *grpcx.Refused {
	t.Helper()
	r, ok := grpcx.AsRefused(err)
	require.True(t, ok, "want a refusal, got %v", err)
	return r
}

func ids(rs []*gamev1.Round) []uint64 {
	out := make([]uint64, len(rs))
	for i, r := range rs {
		out[i] = r.GetId()
	}
	return out
}

func TestListRounds(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a := f.round(t, 7, "slot1", entity.RoundSettled, 100, 0, 0)
	b := f.round(t, 7, "slot2", entity.RoundSettled, 100, 500, time.Hour)
	c := f.round(t, 8, "slot1", entity.RoundSettled, 200, 50, 2*time.Hour)
	f.round(t, 7, "slot1", entity.RoundPending, 100, 0, 3*time.Hour) // not settled: never listed

	res, err := f.rounds.ListRounds(ctx, &gamev1.ListRoundsRequest{})
	require.NoError(t, err)
	assert.Equal(t, []uint64{c, b, a}, ids(res.GetRounds()), "newest first")
	assert.EqualValues(t, 3, res.GetPage().GetTotal())
	assert.EqualValues(t, 1, res.GetPage().GetPage())
	r := res.GetRounds()[1]
	assert.EqualValues(t, 7, r.GetUserId())
	assert.Equal(t, "slot2", r.GetGameCode())
	assert.EqualValues(t, 100, r.GetBet())
	assert.EqualValues(t, 500, r.GetWin())
	assert.EqualValues(t, 1400, r.GetBalanceAfter())
	assert.True(t, base.Add(time.Hour).Equal(r.GetCreatedAt().AsTime()))
	assert.Empty(t, r.GetResultJson(), "lists leave the result out")

	for name, tc := range map[string]struct {
		req  *gamev1.ListRoundsRequest
		want []uint64
	}{
		"user":      {&gamev1.ListRoundsRequest{UserId: 7}, []uint64{b, a}},
		"game":      {&gamev1.ListRoundsRequest{GameCode: "slot1"}, []uint64{c, a}},
		"min win":   {&gamev1.ListRoundsRequest{MinWin: 50}, []uint64{c, b}},
		"from":      {&gamev1.ListRoundsRequest{From: timestamppb.New(base.Add(time.Hour))}, []uint64{c, b}},
		"to":        {&gamev1.ListRoundsRequest{To: timestamppb.New(base.Add(time.Hour))}, []uint64{a}},
		"page":      {&gamev1.ListRoundsRequest{Page: &commonv1.PageRequest{Page: 2, Size: 2}}, []uint64{a}},
		"no player": {&gamev1.ListRoundsRequest{UserId: 9}, []uint64{}},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := f.rounds.ListRounds(ctx, tc.req)
			require.NoError(t, err)
			assert.Equal(t, tc.want, ids(res.GetRounds()))
		})
	}

	_, err = f.rounds.ListRounds(ctx, &gamev1.ListRoundsRequest{GameCode: string(make([]byte, 33))})
	assert.Equal(t, codes.InvalidArgument, refusal(t, err).Status)
}

func TestGetRound(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := f.round(t, 7, "slot1", entity.RoundSettled, 100, 300, 0)
	pending := f.round(t, 7, "slot1", entity.RoundPending, 100, 0, time.Minute)

	res, err := f.rounds.GetRound(ctx, &gamev1.GetRoundRequest{Id: id})
	require.NoError(t, err)
	assert.Equal(t, id, res.GetRound().GetId())
	assert.EqualValues(t, 300, res.GetRound().GetWin())
	assert.JSONEq(t, `{"reels":[[1,2,3]]}`, res.GetRound().GetResultJson())

	for _, missing := range []uint64{pending, id + 1000} {
		_, err = f.rounds.GetRound(ctx, &gamev1.GetRoundRequest{Id: missing})
		r := refusal(t, err)
		assert.Equal(t, codes.NotFound, r.Status)
		assert.Equal(t, errorx.ErrorCodeNotFound, r.ErrorCode)
	}
	_, err = f.rounds.GetRound(ctx, &gamev1.GetRoundRequest{})
	assert.Equal(t, codes.InvalidArgument, refusal(t, err).Status)
}

func TestGetSummary(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.round(t, 7, "slot1", entity.RoundSettled, 100, 0, 0)
	f.round(t, 7, "slot1", entity.RoundSettled, 100, 150, time.Hour)
	f.round(t, 8, "slot1", entity.RoundSettled, 200, 50, 2*time.Hour)
	f.round(t, 8, "slot1", entity.RoundSettled, 999, 999, 48*time.Hour) // after to

	from, to := timestamppb.New(base), timestamppb.New(base.Add(24*time.Hour))
	res, err := f.rounds.GetSummary(ctx, &gamev1.GetSummaryRequest{From: from, To: to})
	require.NoError(t, err)
	s := res.GetSummary()
	assert.True(t, base.Equal(s.GetFrom().AsTime()))
	assert.True(t, to.AsTime().Equal(s.GetTo().AsTime()))
	assert.EqualValues(t, 3, s.GetRounds())
	assert.EqualValues(t, 2, s.GetPlayers())
	assert.EqualValues(t, 400, s.GetTotalBet())
	assert.EqualValues(t, 200, s.GetTotalWin())
	assert.EqualValues(t, 150, s.GetBiggestWin())
	assert.EqualValues(t, 200, s.GetGgr())
	assert.InDelta(t, 0.5, s.GetRtp(), 1e-9)

	// without from: the 24 hours before to
	res, err = f.rounds.GetSummary(ctx, &gamev1.GetSummaryRequest{To: timestamppb.New(base.Add(time.Hour))})
	require.NoError(t, err)
	assert.EqualValues(t, 1, res.GetSummary().GetRounds())
	assert.True(t, base.Add(-23*time.Hour).Equal(res.GetSummary().GetFrom().AsTime()))

	// without either: the last 24 hours, here no rounds and an RTP of 0
	res, err = f.rounds.GetSummary(ctx, &gamev1.GetSummaryRequest{})
	require.NoError(t, err)
	assert.Zero(t, res.GetSummary().GetRounds())
	assert.Zero(t, res.GetSummary().GetRtp())

	_, err = f.rounds.GetSummary(ctx, &gamev1.GetSummaryRequest{From: to, To: from})
	r := refusal(t, err)
	assert.Equal(t, codes.InvalidArgument, r.Status)
	assert.Equal(t, errorx.ErrorCodeInvalidRequest, r.ErrorCode)
}

func TestOnlineAndKick(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.presence.members = []presence.Member{
		{SessionID: "s1", Identity: "7"}, {SessionID: "s2", Identity: "7"}, {SessionID: "s3", Identity: "8"},
		{SessionID: "s4", Identity: ""}, {SessionID: "s5", Identity: "not-a-player"},
	}

	on, err := f.players.ListOnlinePlayers(ctx, &gamev1.ListOnlinePlayersRequest{})
	require.NoError(t, err)
	assert.Equal(t, []uint64{7, 8}, on.GetUserIds(), "each player once")

	res, err := f.players.KickPlayer(ctx, &gamev1.KickPlayerRequest{UserId: 7, Reason: gamev1.KickReason_KICK_REASON_BANNED})
	require.NoError(t, err)
	assert.EqualValues(t, 2, res.GetSessions())
	assert.Equal(t, map[string]string{"s1": protocol.KickBanned, "s2": protocol.KickBanned}, f.presence.kicked)

	res, err = f.players.KickPlayer(ctx, &gamev1.KickPlayerRequest{UserId: 8})
	require.NoError(t, err)
	assert.EqualValues(t, 1, res.GetSessions())
	assert.Equal(t, protocol.KickAdmin, f.presence.kicked["s3"], "no reason is admin")

	res, err = f.players.KickPlayer(ctx, &gamev1.KickPlayerRequest{UserId: 9})
	require.NoError(t, err)
	assert.Zero(t, res.GetSessions(), "not online")

	for name, req := range map[string]*gamev1.KickPlayerRequest{
		"no player":      {},
		"unknown reason": {UserId: 7, Reason: 99},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.players.KickPlayer(ctx, req)
			assert.Equal(t, codes.InvalidArgument, refusal(t, err).Status)
		})
	}
}

// credits is n ascending bets of 1..n whole credits.
func credits(n int) []int64 {
	out := make([]int64, n)
	for i := range out {
		out[i] = int64(i+1) * 100
	}
	return out
}

func TestSettings(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	res, err := f.settings.GetSettings(ctx, &gamev1.GetSettingsRequest{})
	require.NoError(t, err)
	assert.Equal(t, []int64{100, 200, 500}, res.GetSettings().GetBets(), "the configured defaults, in cents")
	assert.False(t, res.GetSettings().GetMaintenance())

	up, err := f.settings.UpdateSettings(ctx, &gamev1.UpdateSettingsRequest{Bets: []int64{100, 1000}, Maintenance: true})
	require.NoError(t, err)
	assert.Equal(t, []int64{100, 1000}, up.GetSettings().GetBets())
	assert.True(t, up.GetSettings().GetMaintenance())
	res, err = f.settings.GetSettings(ctx, &gamev1.GetSettingsRequest{})
	require.NoError(t, err)
	assert.Equal(t, up.GetSettings().GetBets(), res.GetSettings().GetBets())

	for name, bets := range map[string][]int64{
		"none":           nil,
		"21 options":     credits(21), // valid amounts: only the count is wrong
		"not positive":   {0},
		"not ascending":  {200, 100},
		"part of credit": {150},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.settings.UpdateSettings(ctx, &gamev1.UpdateSettingsRequest{Bets: bets})
			r := refusal(t, err)
			assert.Equal(t, codes.InvalidArgument, r.Status)
			assert.Equal(t, errorx.ErrorCodeInvalidRequest, r.ErrorCode)
		})
	}
}

func TestInternalToken(t *testing.T) {
	f := newFixture(t)
	for name, opts := range map[string][]grpc.DialOption{
		"missing": nil,
		"wrong":   {grpcx.WithInternalToken("wrong")},
	} {
		t.Run(name, func(t *testing.T) {
			cc := f.dial(opts...)
			_, err := gamev1.NewPlayerServiceClient(cc).ListOnlinePlayers(context.Background(), &gamev1.ListOnlinePlayersRequest{})
			assert.Equal(t, codes.PermissionDenied, refusal(t, err).Status)
			_, err = gamev1.NewSettingsServiceClient(cc).GetSettings(context.Background(), &gamev1.GetSettingsRequest{})
			assert.Equal(t, codes.PermissionDenied, refusal(t, err).Status)
		})
	}
}
