package handler

import (
	"context"
	"strconv"
	"time"

	"slotdemo/game/internal/dao/roundd"
	"slotdemo/game/internal/model"
	"slotdemo/game/internal/protocol"
	"slotdemo/game/internal/service/notify"
	"slotdemo/game/internal/service/rounds"
	"slotdemo/game/internal/service/settings"
	gamev1 "slotdemo/pkg/pb/slotdemo/game/v1"
	"slotdemo/pkg/pbx"

	"github.com/thor0155/go-framework/errorx"
	"google.golang.org/grpc"
)

// The servers here serve slotdemo.game.v1 for the admin service on the gRPC
// port, which the gateway never routes; the internal token is checked by the
// server's interceptor (ProvideGrpcInterceptors). The request fields' rules
// are in the .proto files, checked before these run. Wallets are platform's
// (docs/10-platform.md).

// roundsServer serves RoundService.
type roundsServer struct {
	gamev1.UnimplementedRoundServiceServer
	rounds *rounds.Service
}

func NewRoundsServer(r *rounds.Service) *roundsServer { return &roundsServer{rounds: r} }

func (s *roundsServer) Register(r grpc.ServiceRegistrar) { gamev1.RegisterRoundServiceServer(r, s) }

func (s *roundsServer) ListRounds(ctx context.Context, req *gamev1.ListRoundsRequest) (*gamev1.ListRoundsResponse, error) {
	page := pbx.PageOf(req.GetPage())
	list, total, err := s.rounds.List(ctx, roundd.RoundFilter{
		UserID: req.GetUserId(), GameCode: req.GetGameCode(), MinWin: req.GetMinWin(),
		From: pbx.FromTimePtr(req.GetFrom()), To: pbx.FromTimePtr(req.GetTo()),
		Offset: page.Offset(), Limit: page.Size,
	})
	if err != nil {
		return nil, err
	}
	out := &gamev1.ListRoundsResponse{Rounds: make([]*gamev1.Round, len(list)), Page: page.Info(total)}
	for i, r := range list {
		out.Rounds[i] = roundMessage(r)
	}
	return out, nil
}

func (s *roundsServer) GetRound(ctx context.Context, req *gamev1.GetRoundRequest) (*gamev1.GetRoundResponse, error) {
	r, err := s.rounds.Get(ctx, req.GetId(), 0)
	if err != nil {
		return nil, err
	}
	return &gamev1.GetRoundResponse{Round: roundMessage(r)}, nil
}

func (s *roundsServer) GetSummary(ctx context.Context, req *gamev1.GetSummaryRequest) (*gamev1.GetSummaryResponse, error) {
	to := time.Now().UTC()
	if req.GetTo() != nil {
		to = req.GetTo().AsTime()
	}
	from := to.Add(-24 * time.Hour)
	if req.GetFrom() != nil {
		from = req.GetFrom().AsTime()
	}
	if !from.Before(to) {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "from must be before to")
	}
	v, err := s.rounds.Summary(ctx, from, to)
	if err != nil {
		return nil, err
	}
	return &gamev1.GetSummaryResponse{Summary: &gamev1.Summary{
		From: pbx.Time(v.From), To: pbx.Time(v.To), Rounds: v.Rounds, Players: v.Players,
		TotalBet: v.TotalBet, TotalWin: v.TotalWin, FreeSpins: v.FreeSpins, BiggestWin: v.BiggestWin,
		Ggr: v.GGR, Rtp: v.RTP,
	}}, nil
}

// roundMessage converts a view; its IDs are decimal numbers.
func roundMessage(r *model.RoundView) *gamev1.Round {
	return &gamev1.Round{
		Id: parseID(r.ID), UserId: parseID(r.UserID), GameCode: r.GameCode, Bet: r.Bet, Win: r.Win,
		IsFreeSpin: r.IsFreeSpin, BalanceAfter: r.BalanceAfter, CreatedAt: pbx.Time(r.CreatedAt),
		ResultJson: string(r.Result),
	}
}

func parseID(s string) uint64 {
	id, _ := strconv.ParseUint(s, 10, 64)
	return id
}

// playersServer serves PlayerService.
type playersServer struct {
	gamev1.UnimplementedPlayerServiceServer
	notifier *notify.Notifier
}

func NewPlayersServer(n *notify.Notifier) *playersServer { return &playersServer{notifier: n} }

func (s *playersServer) Register(r grpc.ServiceRegistrar) { gamev1.RegisterPlayerServiceServer(r, s) }

func (s *playersServer) ListOnlinePlayers(ctx context.Context, _ *gamev1.ListOnlinePlayersRequest) (*gamev1.ListOnlinePlayersResponse, error) {
	ids, err := s.notifier.Online(ctx)
	if err != nil {
		return nil, err
	}
	out := &gamev1.ListOnlinePlayersResponse{UserIds: make([]uint64, 0, len(ids))}
	for _, v := range ids {
		if id := parseID(v); id > 0 {
			out.UserIds = append(out.UserIds, id)
		}
	}
	return out, nil
}

var kickReasons = map[gamev1.KickReason]string{
	gamev1.KickReason_KICK_REASON_UNSPECIFIED: protocol.KickAdmin,
	gamev1.KickReason_KICK_REASON_BANNED:      protocol.KickBanned,
	gamev1.KickReason_KICK_REASON_MAINTENANCE: protocol.KickMaintenance,
	gamev1.KickReason_KICK_REASON_ADMIN:       protocol.KickAdmin,
}

func (s *playersServer) KickPlayer(ctx context.Context, req *gamev1.KickPlayerRequest) (*gamev1.KickPlayerResponse, error) {
	n, err := s.notifier.Kick(ctx, req.GetUserId(), kickReasons[req.GetReason()])
	if err != nil {
		return nil, err
	}
	return &gamev1.KickPlayerResponse{Sessions: uint32(max(n, 0))}, nil
}

// settingsServer serves SettingsService.
type settingsServer struct {
	gamev1.UnimplementedSettingsServiceServer
	settings *settings.Service
}

func NewSettingsServer(s *settings.Service) *settingsServer { return &settingsServer{settings: s} }

func (s *settingsServer) Register(r grpc.ServiceRegistrar) {
	gamev1.RegisterSettingsServiceServer(r, s)
}

func (s *settingsServer) GetSettings(ctx context.Context, _ *gamev1.GetSettingsRequest) (*gamev1.GetSettingsResponse, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	return &gamev1.GetSettingsResponse{Settings: settingsMessage(v)}, nil
}

func (s *settingsServer) UpdateSettings(ctx context.Context, req *gamev1.UpdateSettingsRequest) (*gamev1.UpdateSettingsResponse, error) {
	v, err := s.settings.Update(ctx, settings.Settings{Bets: req.GetBets(), Maintenance: req.GetMaintenance()})
	if err != nil {
		return nil, err
	}
	return &gamev1.UpdateSettingsResponse{Settings: settingsMessage(v)}, nil
}

func settingsMessage(v *settings.Settings) *gamev1.Settings {
	return &gamev1.Settings{Bets: v.Bets, Maintenance: v.Maintenance}
}
