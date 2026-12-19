//go:build e2e

package e2e

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/grpcx"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type lobby struct {
	Games []struct {
		Code   string `json:"code"`
		Name   string `json:"name"`
		Status string `json:"status"`
	} `json:"games"`
	Announcements []struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	} `json:"announcements"`
	Balance int64 `json:"balance"`
}

func getLobby(t *testing.T, p e2ekit.Player) lobby {
	t.Helper()
	r := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/lobby", nil, e2ekit.Bearer(p.Access))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var l lobby
	r.Into(t, &l)
	return l
}

func (l lobby) game(code string) (string, bool) {
	for _, g := range l.Games {
		if g.Code == code {
			return g.Status, true
		}
	}
	return "", false
}

func (l lobby) announced(id string) bool {
	for _, a := range l.Announcements {
		if a.ID == id {
			return true
		}
	}
	return false
}

// testGame adds a game of a provider of the test's own to the catalog (active,
// without a launch URL), so the real game is never changed; the provider's
// cleanup removes both. put replaces its status and launch URL.
func testGame(t *testing.T) (code string, put func(status platformv1.GameStatus, launchURL string)) {
	t.Helper()
	p := e2ekit.NewProvider(t)
	code = fmt.Sprintf("e2e-%d", time.Now().UnixNano())
	g := games(t)
	put = func(status platformv1.GameStatus, launchURL string) {
		t.Helper()
		_, err := g.PutGame(ctx, &platformv1.PutGameRequest{Code: code, Provider: p.Code, Name: "E2E",
			Status: status, Sort: 99, LaunchUrl: launchURL})
		require.NoError(t, err)
	}
	put(platformv1.GameStatus_GAME_STATUS_ACTIVE, "")
	return code, put
}

// The lobby lists the seeded game with the player's balance, created on
// first use with the signup bonus.
func TestLobby(t *testing.T) {
	resp := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/lobby", nil, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	p := e2ekit.NewPlayer(t, "platform")
	l := getLobby(t, p)
	st, ok := l.game(game)
	require.True(t, ok, "lobby games %+v", l.Games)
	require.Equal(t, "active", st, "lobby games")
	require.EqualValues(t, signupBonus, l.Balance, "balance")
	require.NotEmpty(t, l.Announcements, "no announcements")
}

// A game in maintenance is listed with its status; a hidden one is not.
func TestLobbyGameStatus(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	code, put := testGame(t)
	st, _ := getLobby(t, p).game(code)
	require.Equal(t, "active", st, "new game status")
	put(platformv1.GameStatus_GAME_STATUS_MAINTENANCE, "")
	st, _ = getLobby(t, p).game(code)
	require.Equal(t, "maintenance", st, "status")
	put(platformv1.GameStatus_GAME_STATUS_HIDDEN, "")
	_, ok := getLobby(t, p).game(code)
	require.False(t, ok, "hidden game listed")

	// admin still sees it
	g := games(t)
	all, err := g.ListGames(ctx, &platformv1.ListGamesRequest{})
	require.NoError(t, err)
	found := false
	for _, x := range all.GetGames() {
		found = found || x.GetCode() == code && x.GetStatus() == platformv1.GameStatus_GAME_STATUS_HIDDEN && x.GetProvider() != ""
	}
	require.True(t, found, "admin list %v", all)

	_, err = g.DeleteGame(ctx, &platformv1.DeleteGameRequest{Code: code})
	require.NoError(t, err)
	_, err = g.DeleteGame(ctx, &platformv1.DeleteGameRequest{Code: code})
	requireRefused(t, err, codes.NotFound, errorx.ErrorCodeNotFound)
}

func TestGameValidation(t *testing.T) {
	p := e2ekit.NewProvider(t)
	g := games(t)
	active := platformv1.GameStatus_GAME_STATUS_ACTIVE
	for name, bad := range map[string]*platformv1.PutGameRequest{
		"bad code":    {Code: "Bad_Code", Provider: p.Code, Name: "x", Status: active},
		"no status":   {Code: "e2e-bad", Provider: p.Code, Name: "x"},
		"no name":     {Code: "e2e-bad", Provider: p.Code, Status: active},
		"bad url":     {Code: "e2e-bad", Provider: p.Code, Name: "x", Status: active, LaunchUrl: "ftp://x"},
		"no provider": {Code: "e2e-bad", Name: "x", Status: active},
		// every game has a provider that exists
		"unknown provider": {Code: "e2e-bad", Provider: "no-such-provider", Name: "x", Status: active},
	} {
		_, err := g.PutGame(ctx, bad)
		requireRefused(t, err, codes.InvalidArgument, errorx.ErrorCodeInvalidRequest)
		t.Log(name, "refused")
	}
}

// The internal API takes the internal token, over gRPC only: the HTTP
// routes are gone.
func TestInternalAPIRefusesOutsiders(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	for _, path := range []string{"/internal/v1/wallets/" + p.ID, "/internal/v1/games", "/internal/v1/providers"} {
		resp := e2ekit.Call(t, "GET", e2ekit.PlatformURL+path, nil, e2ekit.Internal(t))
		require.Equal(t, 404, resp.Status, "%s: %s", path, resp.Raw)
	}
	for name, opts := range map[string][]grpc.DialOption{
		"no token":     nil,
		"wrong token":  {grpcx.WithInternalToken("wrong")},
		"player token": {grpcx.WithInternalToken(p.Access)},
	} {
		t.Run(name, func(t *testing.T) {
			cc := e2ekit.Dial(t, e2ekit.PlatformGrpcAddr, opts...)
			_, err := platformv1.NewWalletServiceClient(cc).GetWallet(ctx, &platformv1.GetWalletRequest{UserId: e2ekit.UserID(t, p.ID)})
			requireRefused(t, err, codes.PermissionDenied)
		})
	}
	w, err := wallets(t).GetWallet(ctx, &platformv1.GetWalletRequest{UserId: e2ekit.UserID(t, p.ID)})
	require.NoError(t, err)
	require.EqualValues(t, signupBonus, w.GetWallet().GetBalance())
}

// Announcements are shown within their window only.
func TestAnnouncementWindow(t *testing.T) {
	p := e2ekit.NewPlayer(t, "platform")
	a := announcements(t)
	now := time.Now().UTC()
	create := func(req *platformv1.CreateAnnouncementRequest) uint64 {
		t.Helper()
		req.Operator = "e2e"
		r, err := a.CreateAnnouncement(ctx, req)
		require.NoError(t, err)
		id := r.GetAnnouncement().GetId()
		t.Cleanup(func() { _, _ = a.DeleteAnnouncement(ctx, &platformv1.DeleteAnnouncementRequest{Id: id}) })
		return id
	}
	always := create(&platformv1.CreateAnnouncementRequest{Text: "e2e always"})
	current := create(&platformv1.CreateAnnouncementRequest{Text: "e2e now", StartsAt: timestamppb.New(now.Add(-time.Hour)),
		EndsAt: timestamppb.New(now.Add(time.Hour))})
	future := create(&platformv1.CreateAnnouncementRequest{Text: "e2e later", StartsAt: timestamppb.New(now.Add(time.Hour))})
	past := create(&platformv1.CreateAnnouncementRequest{Text: "e2e over", EndsAt: timestamppb.New(now.Add(-time.Minute))})

	l := getLobby(t, p)
	for id, want := range map[uint64]bool{always: true, current: true, future: false, past: false} {
		require.Equal(t, want, l.announced(strconv.FormatUint(id, 10)), "announcement %d: %+v", id, l.Announcements)
	}

	// moving the window shows it
	_, err := a.UpdateAnnouncement(ctx, &platformv1.UpdateAnnouncementRequest{Id: future, Text: "e2e later",
		StartsAt: timestamppb.New(now.Add(-time.Minute)), Operator: "e2e"})
	require.NoError(t, err)
	require.True(t, getLobby(t, p).announced(strconv.FormatUint(future, 10)), "updated announcement not shown")

	_, err = a.DeleteAnnouncement(ctx, &platformv1.DeleteAnnouncementRequest{Id: always})
	require.NoError(t, err)
	require.False(t, getLobby(t, p).announced(strconv.FormatUint(always, 10)), "deleted announcement shown")
	_, err = a.DeleteAnnouncement(ctx, &platformv1.DeleteAnnouncementRequest{Id: always})
	requireRefused(t, err, codes.NotFound, errorx.ErrorCodeNotFound)
	_, err = a.UpdateAnnouncement(ctx, &platformv1.UpdateAnnouncementRequest{Id: always, Text: "x", Operator: "e2e"})
	requireRefused(t, err, codes.NotFound, errorx.ErrorCodeNotFound)
}

func TestAnnouncementValidation(t *testing.T) {
	a := announcements(t)
	now := timestamppb.Now()
	for _, bad := range []*platformv1.CreateAnnouncementRequest{
		{Operator: "e2e"},
		{Text: "x"},
		{Text: "x", Operator: "e2e", StartsAt: now, EndsAt: now},
	} {
		_, err := a.CreateAnnouncement(ctx, bad)
		requireRefused(t, err, codes.InvalidArgument, errorx.ErrorCodeInvalidRequest)
	}
}
