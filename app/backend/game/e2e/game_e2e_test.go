//go:build e2e

package e2e

import (
	"context"
	"strconv"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
	gamev1 "slotdemo/pkg/pb/slotdemo/game/v1"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"
	"slotdemo/pkg/pbx"

	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/grpcx"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
)

const credit = 100 // cents

func TestGameConfig(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	r := e2ekit.Call(t, "GET", gameURL+"/api/game/v1/games/"+game, nil, e2ekit.Bearer(token(t, p)))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var cfg struct {
		Version           string
		Bets              []int64
		Symbols           []struct{ Name string }
		TriggerScatters   int `json:"trigger_scatters"`
		RetriggerScatters int `json:"retrigger_scatters"`
	}
	r.Into(t, &cfg)
	require.NotEmpty(t, cfg.Version, "game config: %s", r.Raw)
	require.Equal(t, 4, cfg.TriggerScatters, "game config: %s", r.Raw)
	require.Equal(t, 3, cfg.RetriggerScatters, "game config: %s", r.Raw)
	require.NotEmpty(t, cfg.Bets, "game config: %s", r.Raw)
	require.EqualValues(t, credit, cfg.Bets[0], "game config: %s", r.Raw)
	require.Len(t, cfg.Symbols, 10, "game config: %s", r.Raw)
	resp := e2ekit.Call(t, "GET", gameURL+"/api/game/v1/games/"+game, nil, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Unauthorized", resp.Error.Code)
}

// Since phase 4.6.3 game takes only its own session tokens: auth's player
// token is refused over REST and WebSocket, and the lobby is platform's.
func TestPlayerTokenRefused(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	resp := e2ekit.Call(t, "GET", gameURL+"/api/game/v1/games/"+game, nil, e2ekit.Bearer(p.Access))
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
	resp = e2ekit.Call(t, "GET", gameURL+"/api/game/v1/rounds", nil, e2ekit.Bearer(p.Access))
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
	resp = e2ekit.Call(t, "GET", gameURL+"/api/game/v1/lobby", nil, e2ekit.Bearer(token(t, p)))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)

	w := dial(t)
	w.send(tHello, map[string]any{"token": p.Access, "client_version": "e2e"})
	m := w.read()
	require.EqualValues(t, tError, m.Type, "want InvalidToken, connection closed: %s", m.CloseReason)
	require.Equal(t, "InvalidToken", decode[wsError](t, m).Code)
}

// A game session plays the game it was launched for (phase 4.6.4): its
// Welcome carries that game's state only, and other games are refused.
func TestSessionPlaysItsGame(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	tok := token(t, p)
	resp := e2ekit.Call(t, "GET", gameURL+"/api/game/v1/games/"+game, nil, e2ekit.Bearer(tok))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "GET", gameURL+"/api/game/v1/games/other-game", nil, e2ekit.Bearer(tok))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)

	w, wel := loginWith(t, tok)
	require.Len(t, wel.GamesState, 1, "welcome games")
	require.EqualValues(t, game, wel.GamesState[0].GameCode, "welcome games")
	id := reqID()
	w.send(tSpinRequest, map[string]any{"req_id": id, "game_code": "other-game", "bet": credit})
	m := w.read()
	e := decode[wsError](t, m)
	require.EqualValues(t, tError, m.Type, "want Forbidden for")
	require.Equal(t, "Forbidden", e.Code, "want Forbidden for")
	require.EqualValues(t, id, e.ReqID, "want Forbidden for")
	// the connection stays usable for its own game
	require.EqualValues(t, tSpinResult, w.spin(reqID(), credit).Type, "spin after refusal")
}

// The wallets moved to platform: game no longer serves them.
func TestWalletMovedToPlatform(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	h := e2ekit.Internal(t)
	tok := token(t, p)
	resp := e2ekit.Call(t, "GET", gameURL+"/api/game/v1/wallet", nil, e2ekit.Bearer(tok))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "GET", gameURL+"/api/game/v1/wallet/ledger", nil, e2ekit.Bearer(tok))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "GET", gameURL+"/internal/v1/wallets/"+p.ID, nil, h)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "POST", gameURL+"/internal/v1/wallets/"+p.ID+"/deposit", map[string]any{"order_id": "1", "amount": credit}, h)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "GET", gameURL+"/internal/v1/ledger", nil, h)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
}

func TestSpinOverWebSocket(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	tok := token(t, p)
	w, wel := loginWith(t, tok)
	require.EqualValues(t, p.ID, wel.UserID, "welcome")
	require.EqualValues(t, 10000*credit, wel.Balance, "welcome")
	require.Len(t, wel.GamesState, 1, "welcome")
	w.send(tPing, nil)
	w.expectMsg(tPong, nil)

	id := reqID()
	m := w.spin(id, credit)
	require.EqualValues(t, tSpinResult, m.Type, "spin: %+v", decode[wsError](t, m))
	res := decode[spinResult](t, m)
	require.EqualValues(t, id, res.ReqID, "result")
	require.NotEmpty(t, res.RoundID, "result: %+v", res)
	require.EqualValues(t, credit, res.Bet, "result")
	require.Len(t, res.Grid, 30, "result")
	var cascadeWin int64
	for _, c := range res.Cascades {
		for _, win := range c.Wins {
			cascadeWin += win.Amount
		}
	}
	if res.TotalWin > 0 && res.FreeSpin == nil {
		require.NotZero(t, cascadeWin, "win without cascades or scatters: %+v", res)
	}
	want := 10000*credit - credit + res.TotalWin
	require.EqualValues(t, want, res.Balance, "balance")
	require.EqualValues(t, want, e2ekit.Balance(t, p), "balance")

	// retrying the same req_id returns the same round and moves no money
	again := decode[spinResult](t, w.spin(id, credit))
	require.EqualValues(t, res.RoundID, again.RoundID, "retry played again")
	require.EqualValues(t, res.Balance, again.Balance, "retry played again")
	require.EqualValues(t, want, e2ekit.Balance(t, p), "retry played again")

	// history
	r := e2ekit.Call(t, "GET", gameURL+"/api/game/v1/rounds", nil, e2ekit.Bearer(tok))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.EqualValues(t, 1, r.Page.Total, "rounds: %s", r.Raw)
	r = e2ekit.Call(t, "GET", gameURL+"/api/game/v1/rounds/"+res.RoundID, nil, e2ekit.Bearer(tok))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.Contains(t, string(r.Raw), `"cascades"`, "round detail: %s", r.Raw)
	// the bet and the win were moved in platform, under one round
	types := map[string]int{}
	refs := map[string]bool{}
	for _, e := range ledger(t, p, "") {
		types[e.Type]++
		if e.Type != "signup_bonus" {
			refs[e.RefType+" "+e.RefID] = true
		}
	}
	require.EqualValues(t, 1, types["bet"], "ledger after spin")
	require.EqualValues(t, (types["payout"] == 1), (res.TotalWin > 0), "ledger after spin")
	require.Len(t, refs, 1, "ledger after spin")

	// another player cannot read this round
	other := e2ekit.NewPlayer(t, "game")
	resp := e2ekit.Call(t, "GET", gameURL+"/api/game/v1/rounds/"+res.RoundID, nil, e2ekit.Bearer(token(t, other)))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)

	// invalid requests are answered with Error and keep the connection
	e := decode[wsError](t, w.spin(reqID(), 3*credit))
	require.Equal(t, "InvalidRequest", e.Code, "bet 3")
	e = decode[wsError](t, w.spin("bad id!", credit))
	require.Equal(t, "InvalidRequest", e.Code, "bad req id")
	w.send(tPing, nil)
	w.expectMsg(tPong, nil)
}

func TestHandshakeRejectsBadToken(t *testing.T) {
	w := dial(t)
	w.send(tHello, map[string]any{"token": "not-a-token"})
	m := w.read()
	require.EqualValues(t, tError, m.Type, "want InvalidToken")
	require.Equal(t, "InvalidToken", decode[wsError](t, m).Code, "want InvalidToken")
	m = w.read()
	require.True(t, m.Closed, "connection should close, got %d", m.Type)
	require.Equal(t, "handshake rejected", m.CloseReason)

	// the first message must be Hello: a spin without logging in is rejected
	w = dial(t)
	w.send(tSpinRequest, map[string]any{"req_id": reqID(), "game_code": game, "bet": credit})
	m = w.read()
	require.EqualValues(t, tError, m.Type)
	require.Equal(t, "InvalidRequest", decode[wsError](t, m).Code)
	m = w.read()
	require.True(t, m.Closed, "connection should close, got %d", m.Type)
}

func TestLatestLoginKicksOldConnection(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	first, _ := login(t, p)
	_, _ = login(t, p)

	var kicked struct {
		Reason string `msgpack:"reason"`
	}
	first.expectMsg(tKicked, &kicked)
	require.Equal(t, "duplicate_login", kicked.Reason, "kick reason")
	require.True(t, first.read().Closed, "old connection should close")
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Top-ups moved to the payment service: game no longer sells packs.
func TestPaymentsMovedOut(t *testing.T) {
	tok := token(t, e2ekit.NewPlayer(t, "game"))
	resp := e2ekit.Call(t, "GET", gameURL+"/api/game/v1/payments/packs", nil, e2ekit.Bearer(tok))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "POST", gameURL+"/api/game/v1/payments", map[string]any{"pack": "pack_100"}, e2ekit.Bearer(tok))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "POST", gameURL+"/api/game/v1/payments/mock/notify", nil, nil)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
}

// A deposit credited in platform is pushed to the player's WebSocket once:
// platform sends game (provider slotdemo) a balance callback and game pushes it.
func TestDepositIsPushed(t *testing.T) {
	p := e2ekit.NewPlayer(t, "game")
	w, _ := login(t, p)
	before := e2ekit.Balance(t, p)
	order := "e2e" + itoa(time.Now().UnixNano())
	wallets := e2ekit.PlatformWallets(t)
	deposit := &platformv1.DepositRequest{UserId: e2ekit.UserID(t, p.ID), OrderId: order, Amount: 5500 * credit, Remark: "pack_500"}
	_, err := wallets.Deposit(context.Background(), deposit)
	require.NoError(t, err)
	_, err = wallets.Deposit(context.Background(), deposit) // a retry writes no second entry
	require.NoError(t, err)

	type push struct {
		Balance int64  `msgpack:"balance"`
		Reason  string `msgpack:"reason"`
		RefID   string `msgpack:"ref_id"`
	}
	var upd push
	w.expectMsg(tBalanceUpdate, &upd)
	require.Equal(t, "deposit", upd.Reason, "deposit push")
	require.EqualValues(t, order, upd.RefID, "deposit push")
	require.EqualValues(t, before+5500*credit, upd.Balance, "deposit push")
	// one entry, one push (ends the connection)
	w.expectNoMsg(time.Second)
}

// Only platform's signed callbacks reach game's callback endpoint.
func TestCallbackNeedsSignature(t *testing.T) {
	body := map[string]any{"event": "balance.changed", "ledger_id": "1", "user_id": "1", "type": "deposit"}
	url := gameURL + "/callbacks/v1/balance"
	resp := e2ekit.Call(t, "POST", url, body, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Unauthorized", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", url, body, map[string]string{
		"X-Provider": "slotdemo", "X-Timestamp": itoa(time.Now().Unix()), "X-Signature": "00"})
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Unauthorized", resp.Error.Code)
}

// The internal API admin calls, over gRPC (docs/02-game-service.md).
func TestInternalAdminAPI(t *testing.T) {
	ctx := context.Background()
	p := e2ekit.NewPlayer(t, "game")
	w, _ := login(t, p)
	before := e2ekit.Balance(t, p)
	cc := e2ekit.Game(t)
	rounds, players := gamev1.NewRoundServiceClient(cc), gamev1.NewPlayerServiceClient(cc)
	uid := e2ekit.UserID(t, p.ID)

	// an admin bonus in platform is pushed
	key := "e2e-adjust-" + itoa(time.Now().UnixNano())
	wallets := e2ekit.PlatformWallets(t)
	_, err := wallets.AdjustWallet(ctx, &platformv1.AdjustWalletRequest{UserId: uid, Kind: platformv1.AdjustKind_ADJUST_KIND_BONUS,
		Amount: 500 * credit, Reason: "goodwill", IdempotencyKey: key, Operator: "e2e-admin"})
	require.NoError(t, err)
	var upd struct {
		Balance int64  `msgpack:"balance"`
		Reason  string `msgpack:"reason"`
	}
	w.expectMsg(tBalanceUpdate, &upd)
	require.Equal(t, "bonus", upd.Reason, "push")
	require.EqualValues(t, before+500*credit, upd.Balance, "push")

	// a spin the player cannot afford is refused by platform and leaves no round
	_, err = wallets.AdjustWallet(ctx, &platformv1.AdjustWalletRequest{UserId: uid, Kind: platformv1.AdjustKind_ADJUST_KIND_CORRECTION,
		Amount: -(before + 500*credit), Reason: "drain", IdempotencyKey: key + "-drain", Operator: "e2e-admin"})
	require.NoError(t, err)
	w.expectMsg(tBalanceUpdate, &upd)
	require.Equal(t, "InsufficientBalance", decode[wsError](t, w.spin(reqID(), credit)).Code, "broke spin")
	list, err := rounds.ListRounds(ctx, &gamev1.ListRoundsRequest{UserId: uid})
	require.NoError(t, err)
	require.Zero(t, list.GetPage().GetTotal(), "refused spin left a round: %v", list)

	// searches and stats
	list, err = rounds.ListRounds(ctx, &gamev1.ListRoundsRequest{Page: pbx.Request(1, 5)})
	require.NoError(t, err)
	require.LessOrEqual(t, len(list.GetRounds()), 5)
	if len(list.GetRounds()) > 0 {
		one, err := rounds.GetRound(ctx, &gamev1.GetRoundRequest{Id: list.GetRounds()[0].GetId()})
		require.NoError(t, err)
		require.NotEmpty(t, one.GetRound().GetResultJson(), "a round's result")
	}
	_, err = rounds.GetRound(ctx, &gamev1.GetRoundRequest{Id: 999999999999})
	requireRefused(t, err, codes.NotFound)
	sum, err := rounds.GetSummary(ctx, &gamev1.GetSummaryRequest{})
	require.NoError(t, err)
	require.True(t, sum.GetSummary().GetFrom().AsTime().Before(sum.GetSummary().GetTo().AsTime()), "summary: %v", sum)

	// presence and kick
	on, err := players.ListOnlinePlayers(ctx, &gamev1.ListOnlinePlayersRequest{})
	require.NoError(t, err)
	require.Contains(t, on.GetUserIds(), uid, "online list misses the player")
	k, err := players.KickPlayer(ctx, &gamev1.KickPlayerRequest{UserId: uid, Reason: gamev1.KickReason_KICK_REASON_ADMIN})
	require.NoError(t, err)
	require.EqualValues(t, 1, k.GetSessions())
	var kicked struct {
		Reason string `msgpack:"reason"`
	}
	w.expectMsg(tKicked, &kicked)
	require.Equal(t, "admin", kicked.Reason, "kick reason")
}

// The internal API takes the internal token, over gRPC only.
func TestInternalAPIRefusesOutsiders(t *testing.T) {
	ctx := context.Background()
	resp := e2ekit.Call(t, "GET", gameURL+"/internal/v1/settings", nil, e2ekit.Internal(t))
	require.Equal(t, 404, resp.Status, "the HTTP route is gone: %s", resp.Raw)

	for name, opts := range map[string][]grpc.DialOption{
		"no token":     nil,
		"wrong token":  {grpcx.WithInternalToken("wrong")},
		"player token": {grpcx.WithInternalToken(e2ekit.NewPlayer(t, "game").Access)},
	} {
		t.Run(name, func(t *testing.T) {
			cc := e2ekit.Dial(t, e2ekit.GameGrpcAddr, opts...)
			_, err := gamev1.NewSettingsServiceClient(cc).GetSettings(ctx, &gamev1.GetSettingsRequest{})
			requireRefused(t, err, codes.PermissionDenied)
		})
	}
}

func requireRefused(t *testing.T, err error, code codes.Code) {
	t.Helper()
	r, ok := grpcx.AsRefused(err)
	require.True(t, ok, "want a refusal, got %v", err)
	require.Equal(t, code, r.Status, "%v", err)
}

func TestMaintenanceBlocksSpins(t *testing.T) {
	ctx := context.Background()
	settings := gamev1.NewSettingsServiceClient(e2ekit.Game(t))
	got, err := settings.GetSettings(ctx, &gamev1.GetSettingsRequest{})
	require.NoError(t, err)
	orig := got.GetSettings()
	t.Cleanup(func() {
		_, _ = settings.UpdateSettings(context.Background(), &gamev1.UpdateSettingsRequest{Bets: orig.GetBets(), Maintenance: orig.GetMaintenance()})
	})

	_, err = settings.UpdateSettings(ctx, &gamev1.UpdateSettingsRequest{Bets: []int64{150}})
	requireRefused(t, err, codes.InvalidArgument)
	_, err = settings.UpdateSettings(ctx, &gamev1.UpdateSettingsRequest{Bets: orig.GetBets(), Maintenance: true})
	require.NoError(t, err)

	p := e2ekit.NewPlayer(t, "game")
	w, _ := login(t, p)
	require.Equal(t, "Maintenance", decode[wsError](t, w.spin(reqID(), credit)).Code, "spin in maintenance")
}
