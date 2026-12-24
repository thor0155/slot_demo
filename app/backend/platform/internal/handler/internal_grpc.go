package handler

import (
	"context"
	"strconv"

	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"
	"slotdemo/pkg/pbx"
	"slotdemo/platform/internal/dao/walletd"
	"slotdemo/platform/internal/model"
	"slotdemo/platform/internal/model/entity"
	"slotdemo/platform/internal/service/callbacks"
	"slotdemo/platform/internal/service/catalog"
	"slotdemo/platform/internal/service/launch"
	"slotdemo/platform/internal/service/providers"
	"slotdemo/platform/internal/service/reports"
	"slotdemo/platform/internal/service/wallets"

	"google.golang.org/grpc"
)

// The servers here serve slotdemo.platform.v1 for admin, payment and
// platform's operators on the gRPC port, which the gateway never routes; the
// internal token is checked by the server's interceptor
// (ProvideGrpcInterceptors). The request fields' rules are in the .proto
// files, checked before these run. Game providers, ours included, use the
// provider API instead (provider.go).

// num reads an ID the views keep as a string; IDs are numbers.
func num(s string) uint64 {
	n, _ := strconv.ParseUint(s, 10, 64)
	return n
}

// keyOf is the enum value of a stored name; an unknown name is the zero
// value (UNSPECIFIED).
func keyOf[K comparable](m map[K]string, name string) K {
	for k, v := range m {
		if v == name {
			return k
		}
	}
	var zero K
	return zero
}

// ---------------------------------------------------------------- wallets

// walletsServer serves WalletService.
type walletsServer struct {
	platformv1.UnimplementedWalletServiceServer
	wallets *wallets.Service
}

func NewWalletsServer(w *wallets.Service) *walletsServer { return &walletsServer{wallets: w} }

func (s *walletsServer) Register(r grpc.ServiceRegistrar) {
	platformv1.RegisterWalletServiceServer(r, s)
}

var ledgerTypes = map[platformv1.LedgerType]string{
	platformv1.LedgerType_LEDGER_TYPE_SIGNUP_BONUS: entity.LedgerSignupBonus,
	platformv1.LedgerType_LEDGER_TYPE_BET:          entity.LedgerBet,
	platformv1.LedgerType_LEDGER_TYPE_PAYOUT:       entity.LedgerPayout,
	platformv1.LedgerType_LEDGER_TYPE_BET_ROLLBACK: entity.LedgerBetRollback,
	platformv1.LedgerType_LEDGER_TYPE_DEPOSIT:      entity.LedgerDeposit,
	platformv1.LedgerType_LEDGER_TYPE_ADMIN_ADJUST: entity.LedgerAdminAdjust,
	platformv1.LedgerType_LEDGER_TYPE_BONUS:        entity.LedgerBonus,
}

var adjustKinds = map[platformv1.AdjustKind]string{
	platformv1.AdjustKind_ADJUST_KIND_BONUS:      wallets.AdjustBonus,
	platformv1.AdjustKind_ADJUST_KIND_CORRECTION: wallets.AdjustCorrection,
}

func ledgerEntry(e *model.LedgerView) *platformv1.LedgerEntry {
	return &platformv1.LedgerEntry{
		Id: num(e.ID), UserId: num(e.UserID), Type: keyOf(ledgerTypes, e.Type), Amount: e.Amount,
		BalanceAfter: e.BalanceAfter, RefType: e.RefType, RefId: e.RefID, Operator: e.Operator, Remark: e.Remark,
		CreatedAt: pbx.Time(e.CreatedAt),
	}
}

func (s *walletsServer) GetWallet(ctx context.Context, req *platformv1.GetWalletRequest) (*platformv1.GetWalletResponse, error) {
	w, err := s.wallets.Get(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	return &platformv1.GetWalletResponse{Wallet: &platformv1.Wallet{
		UserId: num(w.UserID), Balance: w.Balance, UpdatedAt: pbx.Time(w.UpdatedAt)}}, nil
}

func (s *walletsServer) AdjustWallet(ctx context.Context, req *platformv1.AdjustWalletRequest) (*platformv1.AdjustWalletResponse, error) {
	e, err := s.wallets.Adjust(ctx, wallets.AdjustInput{
		UserID: req.GetUserId(), Kind: adjustKinds[req.GetKind()], Amount: req.GetAmount(), Reason: req.GetReason(),
		IdempotencyKey: req.GetIdempotencyKey(), Operator: req.GetOperator()})
	if err != nil {
		return nil, err
	}
	return &platformv1.AdjustWalletResponse{Entry: ledgerEntry(e)}, nil
}

func (s *walletsServer) Deposit(ctx context.Context, req *platformv1.DepositRequest) (*platformv1.DepositResponse, error) {
	e, err := s.wallets.Deposit(ctx, wallets.DepositInput{
		UserID: req.GetUserId(), OrderID: req.GetOrderId(), Amount: req.GetAmount(), Remark: req.GetRemark()})
	if err != nil {
		return nil, err
	}
	return &platformv1.DepositResponse{Entry: ledgerEntry(e)}, nil
}

func (s *walletsServer) ListLedger(ctx context.Context, req *platformv1.ListLedgerRequest) (*platformv1.ListLedgerResponse, error) {
	page := pbx.PageOf(req.GetPage())
	list, total, err := s.wallets.Ledger(ctx, walletd.LedgerFilter{
		UserID: req.GetUserId(), Type: ledgerTypes[req.GetType()],
		From: pbx.FromTimePtr(req.GetFrom()), To: pbx.FromTimePtr(req.GetTo()),
		Offset: page.Offset(), Limit: page.Size,
	})
	if err != nil {
		return nil, err
	}
	out := &platformv1.ListLedgerResponse{Entries: make([]*platformv1.LedgerEntry, len(list)), Page: page.Info(total)}
	for i, e := range list {
		out.Entries[i] = ledgerEntry(e)
	}
	return out, nil
}

// ---------------------------------------------------------------- games

// gamesServer serves GameService.
type gamesServer struct {
	platformv1.UnimplementedGameServiceServer
	catalog *catalog.Service
	launch  *launch.Service
}

func NewGamesServer(c *catalog.Service, l *launch.Service) *gamesServer {
	return &gamesServer{catalog: c, launch: l}
}

func (s *gamesServer) Register(r grpc.ServiceRegistrar) { platformv1.RegisterGameServiceServer(r, s) }

var gameStatuses = map[platformv1.GameStatus]string{
	platformv1.GameStatus_GAME_STATUS_ACTIVE:      entity.GameActive,
	platformv1.GameStatus_GAME_STATUS_MAINTENANCE: entity.GameMaintenance,
	platformv1.GameStatus_GAME_STATUS_HIDDEN:      entity.GameHidden,
}

func gameOf(g *model.GameView) *platformv1.Game {
	out := &platformv1.Game{
		Code: g.Code, Provider: g.Provider, Name: g.Name, Status: keyOf(gameStatuses, g.Status), Sort: int32(g.Sort),
		LaunchUrl: g.LaunchURL, CreatedAt: pbx.Time(g.CreatedAt), UpdatedAt: pbx.Time(g.UpdatedAt),
	}
	if g.IconURL != nil {
		out.IconUrl = *g.IconURL
	}
	if i := g.Info; i != nil {
		out.Info = &platformv1.GameInfo{RtpBp: int32(i.RTPBP), Volatility: i.Volatility, MaxWinX: int32(i.MaxWinX),
			Description: i.Description}
	}
	return out
}

func (s *gamesServer) ListGames(ctx context.Context, _ *platformv1.ListGamesRequest) (*platformv1.ListGamesResponse, error) {
	list, err := s.catalog.Games(ctx)
	if err != nil {
		return nil, err
	}
	out := &platformv1.ListGamesResponse{Games: make([]*platformv1.Game, len(list))}
	for i, g := range list {
		out.Games[i] = gameOf(g)
	}
	return out, nil
}

func (s *gamesServer) PutGame(ctx context.Context, req *platformv1.PutGameRequest) (*platformv1.PutGameResponse, error) {
	g, err := s.catalog.PutGame(ctx, req.GetCode(), catalog.GameInput{
		Provider: req.GetProvider(), Name: req.GetName(), Status: gameStatuses[req.GetStatus()], Sort: int(req.GetSort()),
		LaunchURL: req.GetLaunchUrl()})
	if err != nil {
		return nil, err
	}
	return &platformv1.PutGameResponse{Game: gameOf(g)}, nil
}

func (s *gamesServer) SetGameIcon(ctx context.Context, req *platformv1.SetGameIconRequest) (*platformv1.SetGameIconResponse, error) {
	g, err := s.catalog.PutIcon(ctx, "", req.GetCode(), req.GetImage())
	if err != nil {
		return nil, err
	}
	return &platformv1.SetGameIconResponse{Game: gameOf(model.NewGameView(g))}, nil
}

func (s *gamesServer) SetGameInfo(ctx context.Context, req *platformv1.SetGameInfoRequest) (*platformv1.SetGameInfoResponse, error) {
	i := req.GetInfo()
	g, err := s.catalog.SetInfo(ctx, "", req.GetCode(), catalog.GameInfo{RTPBP: int(i.GetRtpBp()),
		Volatility: i.GetVolatility(), MaxWinX: int(i.GetMaxWinX()), Description: i.GetDescription()})
	if err != nil {
		return nil, err
	}
	return &platformv1.SetGameInfoResponse{Game: gameOf(model.NewGameView(g))}, nil
}

func (s *gamesServer) DeleteGame(ctx context.Context, req *platformv1.DeleteGameRequest) (*platformv1.DeleteGameResponse, error) {
	if err := s.catalog.DeleteGame(ctx, req.GetCode()); err != nil {
		return nil, err
	}
	return &platformv1.DeleteGameResponse{}, nil
}

func (s *gamesServer) TestLaunch(ctx context.Context, req *platformv1.TestLaunchRequest) (*platformv1.TestLaunchResponse, error) {
	lang := req.GetLang()
	if lang == "" {
		lang = launch.Langs[0]
	}
	v, err := s.launch.TestLaunch(ctx, req.GetUserId(), req.GetCode(), lang, req.GetOperator())
	if err != nil {
		return nil, err
	}
	return &platformv1.TestLaunchResponse{Url: v.URL, ExpiresIn: int32(v.ExpiresIn)}, nil
}

// ---------------------------------------------------------------- announcements

// announcementsServer serves AnnouncementService.
type announcementsServer struct {
	platformv1.UnimplementedAnnouncementServiceServer
	catalog *catalog.Service
}

func NewAnnouncementsServer(c *catalog.Service) *announcementsServer {
	return &announcementsServer{catalog: c}
}

func (s *announcementsServer) Register(r grpc.ServiceRegistrar) {
	platformv1.RegisterAnnouncementServiceServer(r, s)
}

func announcementOf(a *model.AnnouncementView) *platformv1.Announcement {
	return &platformv1.Announcement{
		Id: num(a.ID), Text: a.Text, Sort: int32(a.Sort), StartsAt: pbx.TimePtr(a.StartsAt), EndsAt: pbx.TimePtr(a.EndsAt),
		Operator: a.Operator, CreatedAt: pbx.Time(a.CreatedAt), UpdatedAt: pbx.Time(a.UpdatedAt),
	}
}

func (s *announcementsServer) ListAnnouncements(ctx context.Context, _ *platformv1.ListAnnouncementsRequest) (*platformv1.ListAnnouncementsResponse, error) {
	list, err := s.catalog.Announcements(ctx)
	if err != nil {
		return nil, err
	}
	out := &platformv1.ListAnnouncementsResponse{Announcements: make([]*platformv1.Announcement, len(list))}
	for i, a := range list {
		out.Announcements[i] = announcementOf(a)
	}
	return out, nil
}

func (s *announcementsServer) CreateAnnouncement(ctx context.Context, req *platformv1.CreateAnnouncementRequest) (*platformv1.CreateAnnouncementResponse, error) {
	a, err := s.catalog.CreateAnnouncement(ctx, catalog.AnnouncementInput{
		Text: req.GetText(), Sort: int(req.GetSort()), StartsAt: pbx.FromTimePtr(req.GetStartsAt()),
		EndsAt: pbx.FromTimePtr(req.GetEndsAt()), Operator: req.GetOperator(), IdempotencyKey: req.GetIdempotencyKey()})
	if err != nil {
		return nil, err
	}
	return &platformv1.CreateAnnouncementResponse{Announcement: announcementOf(a)}, nil
}

func (s *announcementsServer) UpdateAnnouncement(ctx context.Context, req *platformv1.UpdateAnnouncementRequest) (*platformv1.UpdateAnnouncementResponse, error) {
	a, err := s.catalog.UpdateAnnouncement(ctx, req.GetId(), catalog.AnnouncementInput{
		Text: req.GetText(), Sort: int(req.GetSort()), StartsAt: pbx.FromTimePtr(req.GetStartsAt()),
		EndsAt: pbx.FromTimePtr(req.GetEndsAt()), Operator: req.GetOperator()})
	if err != nil {
		return nil, err
	}
	return &platformv1.UpdateAnnouncementResponse{Announcement: announcementOf(a)}, nil
}

func (s *announcementsServer) DeleteAnnouncement(ctx context.Context, req *platformv1.DeleteAnnouncementRequest) (*platformv1.DeleteAnnouncementResponse, error) {
	if err := s.catalog.DeleteAnnouncement(ctx, req.GetId()); err != nil {
		return nil, err
	}
	return &platformv1.DeleteAnnouncementResponse{}, nil
}

// ---------------------------------------------------------------- providers

// providersServer serves ProviderService.
type providersServer struct {
	platformv1.UnimplementedProviderServiceServer
	providers *providers.Service
	callbacks *callbacks.Service
}

func NewProvidersServer(p *providers.Service, c *callbacks.Service) *providersServer {
	return &providersServer{providers: p, callbacks: c}
}

func (s *providersServer) Register(r grpc.ServiceRegistrar) {
	platformv1.RegisterProviderServiceServer(r, s)
}

var providerStatuses = map[platformv1.ProviderStatus]string{
	platformv1.ProviderStatus_PROVIDER_STATUS_ACTIVE:    entity.ProviderActive,
	platformv1.ProviderStatus_PROVIDER_STATUS_SUSPENDED: entity.ProviderSuspended,
}

var callbackStatuses = map[platformv1.CallbackStatus]string{
	platformv1.CallbackStatus_CALLBACK_STATUS_PENDING:   entity.CallbackPending,
	platformv1.CallbackStatus_CALLBACK_STATUS_DELIVERED: entity.CallbackDelivered,
	platformv1.CallbackStatus_CALLBACK_STATUS_FAILED:    entity.CallbackFailed,
}

func providerOf(p *model.ProviderView) *platformv1.Provider {
	return &platformv1.Provider{
		Code: p.Code, Name: p.Name, Status: keyOf(providerStatuses, p.Status), HasSecret: p.HasSecret,
		CallbackUrl: p.CallbackURL, CreatedAt: pbx.Time(p.CreatedAt), UpdatedAt: pbx.Time(p.UpdatedAt),
	}
}

func (s *providersServer) ListProviders(ctx context.Context, _ *platformv1.ListProvidersRequest) (*platformv1.ListProvidersResponse, error) {
	list, err := s.providers.List(ctx)
	if err != nil {
		return nil, err
	}
	out := &platformv1.ListProvidersResponse{Providers: make([]*platformv1.Provider, len(list))}
	for i, p := range list {
		out.Providers[i] = providerOf(p)
	}
	return out, nil
}

func (s *providersServer) PutProvider(ctx context.Context, req *platformv1.PutProviderRequest) (*platformv1.PutProviderResponse, error) {
	p, err := s.providers.Put(ctx, req.GetCode(), req.GetName(), providerStatuses[req.GetStatus()], req.GetCallbackUrl())
	if err != nil {
		return nil, err
	}
	return &platformv1.PutProviderResponse{Provider: providerOf(p)}, nil
}

func (s *providersServer) SetProviderSecret(ctx context.Context, req *platformv1.SetProviderSecretRequest) (*platformv1.SetProviderSecretResponse, error) {
	secret, err := s.providers.SetSecret(ctx, req.GetCode(), req.GetSecret())
	if err != nil {
		return nil, err
	}
	return &platformv1.SetProviderSecretResponse{Secret: secret}, nil
}

func (s *providersServer) DeleteProvider(ctx context.Context, req *platformv1.DeleteProviderRequest) (*platformv1.DeleteProviderResponse, error) {
	if err := s.providers.Delete(ctx, req.GetCode()); err != nil {
		return nil, err
	}
	return &platformv1.DeleteProviderResponse{}, nil
}

func (s *providersServer) UnlinkPlayer(ctx context.Context, req *platformv1.UnlinkPlayerRequest) (*platformv1.UnlinkPlayerResponse, error) {
	if err := s.providers.Unlink(ctx, req.GetCode(), req.GetUserId()); err != nil {
		return nil, err
	}
	return &platformv1.UnlinkPlayerResponse{}, nil
}

// defaultCallbacks is how many callbacks a list without a limit shows.
const defaultCallbacks = 50

func (s *providersServer) ListCallbacks(ctx context.Context, req *platformv1.ListCallbacksRequest) (*platformv1.ListCallbacksResponse, error) {
	limit := int(req.GetLimit())
	if limit == 0 {
		limit = defaultCallbacks
	}
	list, err := s.callbacks.List(ctx, req.GetCode(), callbackStatuses[req.GetStatus()], limit)
	if err != nil {
		return nil, err
	}
	out := &platformv1.ListCallbacksResponse{Callbacks: make([]*platformv1.Callback, len(list))}
	for i, c := range list {
		out.Callbacks[i] = &platformv1.Callback{
			Id: num(c.ID), LedgerId: num(c.LedgerID), Status: keyOf(callbackStatuses, c.Status),
			Attempts: uint32(max(c.Attempts, 0)), NextAttemptAt: pbx.Time(c.NextAttemptAt), ExpiresAt: pbx.Time(c.ExpiresAt),
			LastError: c.LastError, PayloadJson: string(c.Payload), CreatedAt: pbx.Time(c.CreatedAt),
			DeliveredAt: pbx.TimePtr(c.DeliveredAt),
		}
	}
	return out, nil
}

func (s *providersServer) ResendCallback(ctx context.Context, req *platformv1.ResendCallbackRequest) (*platformv1.ResendCallbackResponse, error) {
	if err := s.callbacks.Resend(ctx, req.GetCode(), req.GetId()); err != nil {
		return nil, err
	}
	return &platformv1.ResendCallbackResponse{}, nil
}

func (s *providersServer) ListTestPlayers(ctx context.Context, _ *platformv1.ListTestPlayersRequest) (*platformv1.ListTestPlayersResponse, error) {
	list, err := s.providers.TestPlayers(ctx)
	if err != nil {
		return nil, err
	}
	out := &platformv1.ListTestPlayersResponse{TestPlayers: make([]*platformv1.TestPlayer, len(list))}
	for i, p := range list {
		out.TestPlayers[i] = &platformv1.TestPlayer{
			UserId: num(p.UserID), Operator: p.Operator, Note: p.Note, CreatedAt: pbx.Time(p.CreatedAt)}
	}
	return out, nil
}

func (s *providersServer) PutTestPlayer(ctx context.Context, req *platformv1.PutTestPlayerRequest) (*platformv1.PutTestPlayerResponse, error) {
	if err := s.providers.PutTestPlayer(ctx, req.GetUserId(), req.GetOperator(), req.GetNote()); err != nil {
		return nil, err
	}
	return &platformv1.PutTestPlayerResponse{}, nil
}

func (s *providersServer) DeleteTestPlayer(ctx context.Context, req *platformv1.DeleteTestPlayerRequest) (*platformv1.DeleteTestPlayerResponse, error) {
	if err := s.providers.DeleteTestPlayer(ctx, req.GetUserId()); err != nil {
		return nil, err
	}
	return &platformv1.DeleteTestPlayerResponse{}, nil
}

// ---------------------------------------------------------------- reports

// reportsServer serves ReportService.
type reportsServer struct {
	platformv1.UnimplementedReportServiceServer
	reports *reports.Service
}

func NewReportsServer(r *reports.Service) *reportsServer { return &reportsServer{reports: r} }

func (s *reportsServer) Register(r grpc.ServiceRegistrar) {
	platformv1.RegisterReportServiceServer(r, s)
}

// reportGroups: UNSPECIFIED is a day.
var reportGroups = map[platformv1.ReportGroup]string{
	platformv1.ReportGroup_REPORT_GROUP_UNSPECIFIED: reports.GroupDay,
	platformv1.ReportGroup_REPORT_GROUP_DAY:         reports.GroupDay,
	platformv1.ReportGroup_REPORT_GROUP_MONTH:       reports.GroupMonth,
	platformv1.ReportGroup_REPORT_GROUP_YEAR:        reports.GroupYear,
}

// playerSorts: UNSPECIFIED is GGR.
var playerSorts = map[platformv1.PlayerSort]string{
	platformv1.PlayerSort_PLAYER_SORT_UNSPECIFIED: "ggr",
	platformv1.PlayerSort_PLAYER_SORT_GGR:         "ggr",
	platformv1.PlayerSort_PLAYER_SORT_BETS:        "bets",
	platformv1.PlayerSort_PLAYER_SORT_WINS:        "wins",
}

// The default sizes of the ranking and of a deposits page.
const (
	defaultTopPlayers = 20
	defaultDeposits   = 500
)

func figuresOf(f reports.Figures) *platformv1.Figures {
	return &platformv1.Figures{Bets: f.Bets, Wins: f.Wins, Ggr: f.GGR, Rtp: f.RTP, Rounds: f.Rounds, Players: f.Players}
}

func (s *reportsServer) GetSummary(ctx context.Context, req *platformv1.GetSummaryRequest) (*platformv1.GetSummaryResponse, error) {
	group := reportGroups[req.GetGroup()]
	r, err := reports.ParseRange(req.GetFrom(), req.GetTo(), group)
	if err != nil {
		return nil, err
	}
	list, err := s.reports.Summary(ctx, r, group)
	if err != nil {
		return nil, err
	}
	out := &platformv1.GetSummaryResponse{Periods: make([]*platformv1.Period, len(list))}
	for i, p := range list {
		out.Periods[i] = &platformv1.Period{
			Period: p.Period, Figures: figuresOf(p.Figures), Bonuses: p.Bonuses, Ngr: p.NGR, Adjustments: p.Adjustments,
			Deposits: p.Deposits, NewWallets: p.NewWallets, Closed: p.Closed,
		}
	}
	return out, nil
}

func (s *reportsServer) GetGameFigures(ctx context.Context, req *platformv1.GetGameFiguresRequest) (*platformv1.GetGameFiguresResponse, error) {
	r, err := reports.ParseRange(req.GetFrom(), req.GetTo(), reportGroups[req.GetGroup()])
	if err != nil {
		return nil, err
	}
	list, err := s.reports.Games(ctx, r)
	if err != nil {
		return nil, err
	}
	out := &platformv1.GetGameFiguresResponse{Games: make([]*platformv1.GameFigures, len(list))}
	for i, g := range list {
		out.Games[i] = &platformv1.GameFigures{GameCode: g.GameCode, Provider: g.Provider, Figures: figuresOf(g.Figures)}
	}
	return out, nil
}

func (s *reportsServer) GetTopPlayers(ctx context.Context, req *platformv1.GetTopPlayersRequest) (*platformv1.GetTopPlayersResponse, error) {
	r, err := reports.ParseRange(req.GetFrom(), req.GetTo(), "")
	if err != nil {
		return nil, err
	}
	limit := int(req.GetLimit())
	if limit == 0 {
		limit = defaultTopPlayers
	}
	list, err := s.reports.Players(ctx, r, playerSorts[req.GetSort()], limit)
	if err != nil {
		return nil, err
	}
	out := &platformv1.GetTopPlayersResponse{Players: make([]*platformv1.PlayerFigures, len(list))}
	for i, p := range list {
		out.Players[i] = &platformv1.PlayerFigures{UserId: num(p.UserID), Bets: p.Bets, Wins: p.Wins, Ggr: p.GGR, Rounds: p.Rounds}
	}
	return out, nil
}

func (s *reportsServer) ListDeposits(ctx context.Context, req *platformv1.ListDepositsRequest) (*platformv1.ListDepositsResponse, error) {
	r, err := reports.ParseRange(req.GetFrom(), req.GetTo(), "")
	if err != nil {
		return nil, err
	}
	limit := int(req.GetLimit())
	if limit == 0 {
		limit = defaultDeposits
	}
	page, err := s.reports.Deposits(ctx, r, strconv.FormatUint(req.GetAfter(), 10), limit)
	if err != nil {
		return nil, err
	}
	out := &platformv1.ListDepositsResponse{Deposits: make([]*platformv1.Deposit, len(page.Deposits)), NextAfter: num(page.NextAfter)}
	for i, d := range page.Deposits {
		out.Deposits[i] = &platformv1.Deposit{
			OrderId: d.OrderID, UserId: num(d.UserID), Amount: d.Amount, LedgerId: num(d.LedgerID), CreatedAt: pbx.Time(d.CreatedAt)}
	}
	return out, nil
}

func (s *reportsServer) RebuildReport(ctx context.Context, req *platformv1.RebuildReportRequest) (*platformv1.RebuildReportResponse, error) {
	r, err := reports.ParseRange(req.GetFrom(), req.GetTo(), "")
	if err != nil {
		return nil, err
	}
	list, err := s.reports.RebuildRange(ctx, r)
	if err != nil {
		return nil, err
	}
	out := &platformv1.RebuildReportResponse{Days: make([]*platformv1.RebuiltDay, len(list))}
	for i, d := range list {
		out.Days[i] = &platformv1.RebuiltDay{Day: d.Day, Status: d.Status, Bets: d.Bets, Wins: d.Wins, Rounds: d.Rounds, Players: d.Players}
	}
	return out, nil
}
