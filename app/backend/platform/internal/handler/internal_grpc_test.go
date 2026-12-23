package handler_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	commonv1 "slotdemo/pkg/pb/slotdemo/common/v1"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"
	"slotdemo/platform/cmd/migrate/migration"
	"slotdemo/platform/internal/config"
	"slotdemo/platform/internal/dao/callbackd"
	"slotdemo/platform/internal/dao/catalogd"
	"slotdemo/platform/internal/dao/providerd"
	"slotdemo/platform/internal/dao/reportd"
	"slotdemo/platform/internal/dao/walletd"
	"slotdemo/platform/internal/handler"
	"slotdemo/platform/internal/service/callbacks"
	"slotdemo/platform/internal/service/catalog"
	"slotdemo/platform/internal/service/events"
	"slotdemo/platform/internal/service/infra"
	"slotdemo/platform/internal/service/launch"
	"slotdemo/platform/internal/service/providers"
	"slotdemo/platform/internal/service/reports"
	"slotdemo/platform/internal/service/wallets"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/grpcserver"
	"github.com/thor0155/go-framework/grpcx"
	"github.com/thor0155/go-framework/security"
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

const token = "internal-token"

type fixture struct {
	wallets       platformv1.WalletServiceClient
	games         platformv1.GameServiceClient
	announcements platformv1.AnnouncementServiceClient
	providers     platformv1.ProviderServiceClient
	reports       platformv1.ReportServiceClient
	dial          func(...grpc.DialOption) *grpcx.ClientConn
}

// newFixture serves the platform services, as the platform server does,
// on an in-memory listener over an emptied database. Issuing a test launch
// needs Redis and is left to the end-to-end suite; its refusals are
// tested here.
func newFixture(t *testing.T) *fixture {
	g := mysqlEnv.DB(t)
	for _, table := range []string{"wallet_ledger", "wallets", "provider_callbacks", "provider_players", "test_players",
		"game_icons", "games", "providers", "announcements", "report_days", "report_player_daily", "report_wallet_daily"} {
		require.NoError(t, g.Exec("DELETE FROM "+table).Error)
	}
	mysql := testDB{g: g}
	cfg := &config.Config{ReportTimezone: "Asia/Taipei", ReportCloseAfter: time.Hour, CallbackMaxAge: time.Hour}
	box, err := security.NewSecretBox(bytes.Repeat([]byte{7}, 32))
	require.NoError(t, err)
	cb := callbacks.NewService(cfg, mysql, callbackd.NewCallbackDao(), providerd.NewProviderDao())
	w := wallets.NewService(cfg, mysql, walletd.NewWalletDao(), events.NewWriter(events.ProvideStore(nil)), cb)
	cat := catalog.NewService(mysql, catalogd.NewCatalogDao(), providerd.NewProviderDao(), w)
	pv := providers.NewService(mysql, providerd.NewProviderDao(), catalogd.NewCatalogDao(), &infra.ProviderSecretBox{SecretBox: box})
	srv, err := grpcserver.New(&grpcserver.GrpcServerConfig{},
		handler.ProvideGrpcServices(
			handler.NewWalletsServer(w),
			// no Redis nor token versions: only refusals are tested
			handler.NewGamesServer(cat, launch.NewService(mysql, nil, cat, providerd.NewProviderDao(), nil, zap.NewNop())),
			handler.NewAnnouncementsServer(cat),
			handler.NewProvidersServer(pv, cb),
			handler.NewReportsServer(reports.NewService(cfg, mysql, reportd.NewReportDao(), zap.NewNop())),
		),
		handler.ProvideGrpcInterceptors(infra.InternalToken(token)), nil, nil, zaptest.NewLogger(t)) // nil: no metrics, no tracing
	require.NoError(t, err)
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.Server().Serve(lis) }()
	t.Cleanup(srv.Server().Stop)
	f := &fixture{}
	f.dial = func(opts ...grpc.DialOption) *grpcx.ClientConn {
		opts = append([]grpc.DialOption{grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		})}, opts...)
		cc, err := grpcx.Dial("platform", "passthrough:///bufnet", 5*time.Second, opts...)
		require.NoError(t, err)
		t.Cleanup(func() { _ = cc.Close(context.Background()) })
		return cc
	}
	cc := f.dial(grpcx.WithInternalToken(token))
	f.wallets = platformv1.NewWalletServiceClient(cc)
	f.games = platformv1.NewGameServiceClient(cc)
	f.announcements = platformv1.NewAnnouncementServiceClient(cc)
	f.providers = platformv1.NewProviderServiceClient(cc)
	f.reports = platformv1.NewReportServiceClient(cc)
	return f
}

// requireRefused asserts err is a refusal with the gRPC code and, when
// given, the errorx code.
func requireRefused(t *testing.T, err error, c codes.Code, code ...errorx.ErrorCode) {
	t.Helper()
	r, ok := grpcx.AsRefused(err)
	require.True(t, ok, "want a refusal, got %v", err)
	assert.Equal(t, c, r.Status, "%v", err)
	if len(code) > 0 {
		assert.Equal(t, code[0], r.ErrorCode, "%v", err)
	}
}

func TestWallets(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	w, err := f.wallets.GetWallet(ctx, &platformv1.GetWalletRequest{UserId: 7})
	require.NoError(t, err)
	assert.EqualValues(t, 7, w.GetWallet().GetUserId())
	assert.Zero(t, w.GetWallet().GetBalance(), "a new wallet, without a signup bonus here")

	d := &platformv1.DepositRequest{UserId: 7, OrderId: "order-1", Amount: 5000, Remark: "pack_50"}
	first, err := f.wallets.Deposit(ctx, d)
	require.NoError(t, err)
	e := first.GetEntry()
	assert.Equal(t, platformv1.LedgerType_LEDGER_TYPE_DEPOSIT, e.GetType())
	assert.EqualValues(t, 5000, e.GetAmount())
	assert.EqualValues(t, 5000, e.GetBalanceAfter())
	assert.Equal(t, "payment", e.GetRefType())
	assert.Equal(t, "order-1", e.GetRefId())
	assert.NotZero(t, e.GetId())
	assert.NotNil(t, e.GetCreatedAt())

	again, err := f.wallets.Deposit(ctx, d)
	require.NoError(t, err)
	assert.Equal(t, e.GetId(), again.GetEntry().GetId(), "a retry answers the first entry")
	_, err = f.wallets.Deposit(ctx, &platformv1.DepositRequest{UserId: 7, OrderId: "order-1", Amount: 6000})
	requireRefused(t, err, codes.FailedPrecondition, errorx.ErrorCodeConflict)

	adj := &platformv1.AdjustWalletRequest{UserId: 7, Kind: platformv1.AdjustKind_ADJUST_KIND_BONUS, Amount: 1000,
		Reason: "welcome back", IdempotencyKey: "adjust-0001", Operator: "admin:1"}
	bonus, err := f.wallets.AdjustWallet(ctx, adj)
	require.NoError(t, err)
	assert.Equal(t, platformv1.LedgerType_LEDGER_TYPE_BONUS, bonus.GetEntry().GetType())
	assert.EqualValues(t, 6000, bonus.GetEntry().GetBalanceAfter())
	assert.Equal(t, "admin:1", bonus.GetEntry().GetOperator())

	// a debit past the balance: the wallet's own code, handed on
	_, err = f.wallets.AdjustWallet(ctx, &platformv1.AdjustWalletRequest{UserId: 7,
		Kind: platformv1.AdjustKind_ADJUST_KIND_CORRECTION, Amount: -7000, Reason: "too much",
		IdempotencyKey: "adjust-0002", Operator: "admin:1"})
	requireRefused(t, err, codes.FailedPrecondition, "InsufficientBalance")

	for _, bad := range []*platformv1.AdjustWalletRequest{
		{UserId: 7, Kind: platformv1.AdjustKind_ADJUST_KIND_BONUS, Amount: 0, Reason: "r", IdempotencyKey: "adjust-0003", Operator: "a"},
		{UserId: 7, Amount: 1, Reason: "r", IdempotencyKey: "adjust-0003", Operator: "a"},
		{UserId: 7, Kind: platformv1.AdjustKind_ADJUST_KIND_BONUS, Amount: 1, Reason: "r", IdempotencyKey: "short", Operator: "a"},
		{UserId: 0, Kind: platformv1.AdjustKind_ADJUST_KIND_BONUS, Amount: 1, Reason: "r", IdempotencyKey: "adjust-0003", Operator: "a"},
	} {
		_, err = f.wallets.AdjustWallet(ctx, bad)
		requireRefused(t, err, codes.InvalidArgument)
	}

	_, err = f.wallets.Deposit(ctx, &platformv1.DepositRequest{UserId: 8, OrderId: "order-2", Amount: 100})
	require.NoError(t, err)

	all, err := f.wallets.ListLedger(ctx, &platformv1.ListLedgerRequest{})
	require.NoError(t, err)
	assert.EqualValues(t, 3, all.GetPage().GetTotal())
	require.Len(t, all.GetEntries(), 3)
	assert.EqualValues(t, 8, all.GetEntries()[0].GetUserId(), "newest first")

	mine, err := f.wallets.ListLedger(ctx, &platformv1.ListLedgerRequest{UserId: 7,
		Type: platformv1.LedgerType_LEDGER_TYPE_DEPOSIT, Page: &commonv1.PageRequest{Page: 1, Size: 1}})
	require.NoError(t, err)
	assert.EqualValues(t, 1, mine.GetPage().GetTotal())
	require.Len(t, mine.GetEntries(), 1)
	assert.Equal(t, "order-1", mine.GetEntries()[0].GetRefId())

	later, err := f.wallets.ListLedger(ctx, &platformv1.ListLedgerRequest{From: timestamppb.New(time.Now().Add(time.Hour))})
	require.NoError(t, err)
	assert.Empty(t, later.GetEntries())

	_, err = f.wallets.ListLedger(ctx, &platformv1.ListLedgerRequest{Type: platformv1.LedgerType(99)})
	requireRefused(t, err, codes.InvalidArgument)
}

// icon is a square PNG of side pixels.
func icon(t *testing.T, side int) []byte {
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, side, side))))
	return b.Bytes()
}

func TestCatalog(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	_, err := f.games.PutGame(ctx, &platformv1.PutGameRequest{Code: "star-slots", Provider: "acme", Name: "Star Slots",
		Status: platformv1.GameStatus_GAME_STATUS_HIDDEN})
	requireRefused(t, err, codes.InvalidArgument) // no such provider

	p, err := f.providers.PutProvider(ctx, &platformv1.PutProviderRequest{Code: "acme", Name: "Acme",
		Status: platformv1.ProviderStatus_PROVIDER_STATUS_ACTIVE, CallbackUrl: "https://acme.example/cb"})
	require.NoError(t, err)
	assert.Equal(t, platformv1.ProviderStatus_PROVIDER_STATUS_ACTIVE, p.GetProvider().GetStatus())
	assert.False(t, p.GetProvider().GetHasSecret())

	put := &platformv1.PutGameRequest{Code: "star-slots", Provider: "acme", Name: "Star Slots",
		Status: platformv1.GameStatus_GAME_STATUS_MAINTENANCE, Sort: 3, LaunchUrl: "https://acme.example/play"}
	g, err := f.games.PutGame(ctx, put)
	require.NoError(t, err)
	assert.Equal(t, platformv1.GameStatus_GAME_STATUS_MAINTENANCE, g.GetGame().GetStatus())
	assert.EqualValues(t, 3, g.GetGame().GetSort())
	assert.Empty(t, g.GetGame().GetIconUrl())

	for _, bad := range []*platformv1.PutGameRequest{
		{Code: "star-slots", Provider: "acme", Name: "Star Slots", Status: platformv1.GameStatus_GAME_STATUS_ACTIVE, LaunchUrl: "ftp://acme.example"},
		{Code: "star-slots", Provider: "acme", Name: "Star Slots"},
		{Code: "Star Slots", Provider: "acme", Name: "Star Slots", Status: platformv1.GameStatus_GAME_STATUS_ACTIVE},
	} {
		_, err = f.games.PutGame(ctx, bad)
		requireRefused(t, err, codes.InvalidArgument)
	}

	withIcon, err := f.games.SetGameIcon(ctx, &platformv1.SetGameIconRequest{Code: "star-slots", Image: icon(t, 256)})
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(withIcon.GetGame().GetIconUrl(), "/api/platform/v1/games/star-slots/icon?v="),
		withIcon.GetGame().GetIconUrl())
	_, err = f.games.SetGameIcon(ctx, &platformv1.SetGameIconRequest{Code: "star-slots", Image: icon(t, 100)})
	requireRefused(t, err, codes.InvalidArgument)

	list, err := f.games.ListGames(ctx, &platformv1.ListGamesRequest{})
	require.NoError(t, err)
	require.Len(t, list.GetGames(), 1)
	assert.Equal(t, "acme", list.GetGames()[0].GetProvider())
	assert.Equal(t, withIcon.GetGame().GetIconUrl(), list.GetGames()[0].GetIconUrl())

	_, err = f.providers.DeleteProvider(ctx, &platformv1.DeleteProviderRequest{Code: "acme"})
	requireRefused(t, err, codes.FailedPrecondition) // its game is still there

	_, err = f.games.DeleteGame(ctx, &platformv1.DeleteGameRequest{Code: "star-slots"})
	require.NoError(t, err)
	_, err = f.games.DeleteGame(ctx, &platformv1.DeleteGameRequest{Code: "star-slots"})
	requireRefused(t, err, codes.NotFound)

	// announcements
	starts := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	create := &platformv1.CreateAnnouncementRequest{Text: "Welcome", Sort: 1, StartsAt: timestamppb.New(starts),
		Operator: "admin:1", IdempotencyKey: "notice-0001"}
	a, err := f.announcements.CreateAnnouncement(ctx, create)
	require.NoError(t, err)
	assert.True(t, a.GetAnnouncement().GetStartsAt().AsTime().Equal(starts))
	assert.Nil(t, a.GetAnnouncement().GetEndsAt())
	again, err := f.announcements.CreateAnnouncement(ctx, create)
	require.NoError(t, err)
	assert.Equal(t, a.GetAnnouncement().GetId(), again.GetAnnouncement().GetId(), "a retry answers the first")
	_, err = f.announcements.CreateAnnouncement(ctx, &platformv1.CreateAnnouncementRequest{Text: "x", Operator: "a", IdempotencyKey: "short"})
	requireRefused(t, err, codes.InvalidArgument)

	id := a.GetAnnouncement().GetId()
	u, err := f.announcements.UpdateAnnouncement(ctx, &platformv1.UpdateAnnouncementRequest{Id: id, Text: "Welcome!", Operator: "admin:2"})
	require.NoError(t, err)
	assert.Equal(t, "Welcome!", u.GetAnnouncement().GetText())
	assert.Nil(t, u.GetAnnouncement().GetStartsAt(), "every field is replaced")
	assert.Equal(t, "admin:2", u.GetAnnouncement().GetOperator())

	notices, err := f.announcements.ListAnnouncements(ctx, &platformv1.ListAnnouncementsRequest{})
	require.NoError(t, err)
	require.Len(t, notices.GetAnnouncements(), 1)

	_, err = f.announcements.DeleteAnnouncement(ctx, &platformv1.DeleteAnnouncementRequest{Id: id})
	require.NoError(t, err)
	_, err = f.announcements.DeleteAnnouncement(ctx, &platformv1.DeleteAnnouncementRequest{Id: id})
	requireRefused(t, err, codes.NotFound)
	_, err = f.announcements.UpdateAnnouncement(ctx, &platformv1.UpdateAnnouncementRequest{Id: id, Text: "x", Operator: "a"})
	requireRefused(t, err, codes.NotFound)
}

// A test launch is refused, with its code, for a player not kept for
// testing and while the game's provider is suspended.
func TestTestLaunchRefusals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	_, err := f.providers.PutProvider(ctx, &platformv1.PutProviderRequest{Code: "acme", Name: "Acme",
		Status: platformv1.ProviderStatus_PROVIDER_STATUS_SUSPENDED})
	require.NoError(t, err)
	_, err = f.games.PutGame(ctx, &platformv1.PutGameRequest{Code: "star-slots", Provider: "acme", Name: "Star",
		Status: platformv1.GameStatus_GAME_STATUS_HIDDEN, LaunchUrl: "https://acme.example/play"})
	require.NoError(t, err)
	launch := &platformv1.TestLaunchRequest{Code: "star-slots", UserId: 42, Operator: "ops"}

	_, err = f.games.TestLaunch(ctx, launch)
	requireRefused(t, err, codes.PermissionDenied, errorx.ErrorCodeForbidden)

	_, err = f.providers.PutTestPlayer(ctx, &platformv1.PutTestPlayerRequest{UserId: 42, Operator: "ops"})
	require.NoError(t, err)
	_, err = f.games.TestLaunch(ctx, launch)
	requireRefused(t, err, codes.FailedPrecondition, "Maintenance")
}

func TestProviders(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	_, err := f.providers.SetProviderSecret(ctx, &platformv1.SetProviderSecretRequest{Code: "acme"})
	requireRefused(t, err, codes.NotFound)

	_, err = f.providers.PutProvider(ctx, &platformv1.PutProviderRequest{Code: "acme", Name: "Acme",
		Status: platformv1.ProviderStatus_PROVIDER_STATUS_SUSPENDED})
	require.NoError(t, err)
	s, err := f.providers.SetProviderSecret(ctx, &platformv1.SetProviderSecretRequest{Code: "acme"})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(s.GetSecret()), 32, "a new random secret")
	imported := strings.Repeat("s", 40)
	s, err = f.providers.SetProviderSecret(ctx, &platformv1.SetProviderSecretRequest{Code: "acme", Secret: imported})
	require.NoError(t, err)
	assert.Equal(t, imported, s.GetSecret())
	_, err = f.providers.SetProviderSecret(ctx, &platformv1.SetProviderSecretRequest{Code: "acme", Secret: "short"})
	requireRefused(t, err, codes.InvalidArgument)

	list, err := f.providers.ListProviders(ctx, &platformv1.ListProvidersRequest{})
	require.NoError(t, err)
	require.Len(t, list.GetProviders(), 1)
	assert.True(t, list.GetProviders()[0].GetHasSecret())
	assert.Equal(t, platformv1.ProviderStatus_PROVIDER_STATUS_SUSPENDED, list.GetProviders()[0].GetStatus())

	_, err = f.providers.PutProvider(ctx, &platformv1.PutProviderRequest{Code: "acme", Name: "Acme"})
	requireRefused(t, err, codes.InvalidArgument) // a status is required

	cbs, err := f.providers.ListCallbacks(ctx, &platformv1.ListCallbacksRequest{Code: "acme",
		Status: platformv1.CallbackStatus_CALLBACK_STATUS_FAILED})
	require.NoError(t, err)
	assert.Empty(t, cbs.GetCallbacks())
	_, err = f.providers.ResendCallback(ctx, &platformv1.ResendCallbackRequest{Code: "acme", Id: 1})
	requireRefused(t, err, codes.NotFound)
	_, err = f.providers.ListCallbacks(ctx, &platformv1.ListCallbacksRequest{Code: "acme", Limit: 201})
	requireRefused(t, err, codes.InvalidArgument)

	_, err = f.providers.PutTestPlayer(ctx, &platformv1.PutTestPlayerRequest{UserId: 42, Operator: "ops", Note: "QA"})
	require.NoError(t, err)
	players, err := f.providers.ListTestPlayers(ctx, &platformv1.ListTestPlayersRequest{})
	require.NoError(t, err)
	require.Len(t, players.GetTestPlayers(), 1)
	assert.EqualValues(t, 42, players.GetTestPlayers()[0].GetUserId())
	assert.Equal(t, "QA", players.GetTestPlayers()[0].GetNote())
	_, err = f.providers.DeleteTestPlayer(ctx, &platformv1.DeleteTestPlayerRequest{UserId: 42})
	require.NoError(t, err)
	players, err = f.providers.ListTestPlayers(ctx, &platformv1.ListTestPlayersRequest{})
	require.NoError(t, err)
	assert.Empty(t, players.GetTestPlayers())

	_, err = f.providers.DeleteProvider(ctx, &platformv1.DeleteProviderRequest{Code: "acme"})
	require.NoError(t, err)
	_, err = f.providers.DeleteProvider(ctx, &platformv1.DeleteProviderRequest{Code: "acme"})
	requireRefused(t, err, codes.NotFound)
}

func TestReports(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	taipei, err := time.LoadLocation("Asia/Taipei")
	require.NoError(t, err)
	today := time.Now().In(taipei).Format(time.DateOnly)

	for i, user := range []uint64{7, 8, 7} {
		_, err := f.wallets.Deposit(ctx, &platformv1.DepositRequest{UserId: user, OrderId: "order-" + string(rune('a'+i)), Amount: 1000})
		require.NoError(t, err)
	}

	first, err := f.reports.ListDeposits(ctx, &platformv1.ListDepositsRequest{From: today, To: today, Limit: 2})
	require.NoError(t, err)
	require.Len(t, first.GetDeposits(), 2)
	assert.Equal(t, "order-a", first.GetDeposits()[0].GetOrderId())
	assert.EqualValues(t, 7, first.GetDeposits()[0].GetUserId())
	assert.NotZero(t, first.GetNextAfter())
	rest, err := f.reports.ListDeposits(ctx, &platformv1.ListDepositsRequest{From: today, To: today, After: first.GetNextAfter()})
	require.NoError(t, err)
	require.Len(t, rest.GetDeposits(), 1)
	assert.Equal(t, "order-c", rest.GetDeposits()[0].GetOrderId())
	assert.Zero(t, rest.GetNextAfter(), "the last page")

	rebuilt, err := f.reports.RebuildReport(ctx, &platformv1.RebuildReportRequest{From: today, To: today})
	require.NoError(t, err)
	require.Len(t, rebuilt.GetDays(), 1)
	assert.Equal(t, today, rebuilt.GetDays()[0].GetDay())
	assert.Equal(t, "open", rebuilt.GetDays()[0].GetStatus())

	sum, err := f.reports.GetSummary(ctx, &platformv1.GetSummaryRequest{From: today, To: today})
	require.NoError(t, err)
	require.Len(t, sum.GetPeriods(), 1)
	assert.Equal(t, today, sum.GetPeriods()[0].GetPeriod())
	assert.EqualValues(t, 3000, sum.GetPeriods()[0].GetDeposits())
	assert.EqualValues(t, 2, sum.GetPeriods()[0].GetNewWallets())
	assert.NotNil(t, sum.GetPeriods()[0].GetFigures())
	assert.False(t, sum.GetPeriods()[0].GetClosed())

	games, err := f.reports.GetGameFigures(ctx, &platformv1.GetGameFiguresRequest{From: today, To: today})
	require.NoError(t, err)
	assert.Empty(t, games.GetGames(), "nothing played")
	players, err := f.reports.GetTopPlayers(ctx, &platformv1.GetTopPlayersRequest{From: today, To: today,
		Sort: platformv1.PlayerSort_PLAYER_SORT_BETS})
	require.NoError(t, err)
	assert.Empty(t, players.GetPlayers())

	_, err = f.reports.GetSummary(ctx, &platformv1.GetSummaryRequest{From: today, To: "2020-01-01"})
	requireRefused(t, err, codes.InvalidArgument) // reversed
	_, err = f.reports.GetTopPlayers(ctx, &platformv1.GetTopPlayersRequest{From: today, To: today, Limit: 101})
	requireRefused(t, err, codes.InvalidArgument)
	_, err = f.reports.ListDeposits(ctx, &platformv1.ListDepositsRequest{From: "today", To: today})
	requireRefused(t, err, codes.InvalidArgument)
}

func TestInternalToken(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, opts := range [][]grpc.DialOption{nil, {grpcx.WithInternalToken("wrong")}} {
		_, err := platformv1.NewWalletServiceClient(f.dial(opts...)).GetWallet(ctx, &platformv1.GetWalletRequest{UserId: 1})
		requireRefused(t, err, codes.PermissionDenied)
	}
}
