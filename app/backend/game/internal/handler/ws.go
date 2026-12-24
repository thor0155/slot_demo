package handler

import (
	"context"
	"time"

	"slotdemo/game/internal/protocol"
	"slotdemo/game/internal/service/demo"
	"slotdemo/game/internal/service/infra"
	"slotdemo/game/internal/service/notify"
	"slotdemo/game/internal/service/spins"

	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/realtime"
	"github.com/vmihailenco/msgpack/v5"
	"go.uber.org/zap"
)

// Session values.
const (
	keyUserID       = "uid"
	keyTokenVersion = "tv"
	keyGame         = "game" // the game the session was launched for
	keyDemo         = "demo" // demo play: the demo wallet's ID
)

// wsHandler serves the player WebSocket (docs/07-protocol.md), for players
// and for demo play.
type wsHandler struct {
	verifier *authx.Verifier
	demo     *demo.Verifier
	games    *infra.SessionGames
	versions authx.TokenVersionStore
	spins    *spins.Service
	notifier *notify.Notifier
	logger   *zap.Logger
}

func NewWSHandler(v *authx.Verifier, dv *demo.Verifier, sg *infra.SessionGames, versions authx.TokenVersionStore,
	sp *spins.Service, n *notify.Notifier, logger *zap.Logger) *wsHandler {
	return &wsHandler{verifier: v, demo: dv, games: sg, versions: versions, spins: sp, notifier: n, logger: logger.Named("ws")}
}

func (h *wsHandler) Register(r *realtime.Router) {
	r.OnConnected(h.hello)
	r.OnStream(protocol.TypePing, h.ping)
	r.OnStream(protocol.TypeSpinRequest, h.spin)
	r.OnStream(protocol.TypeDemoRefill, h.demoRefill)
	// a spin is a trace of its own: the debit and credit calls to platform,
	// the statements and the round.closed event join it (pings are not traced)
	r.Trace(protocol.TypeSpinRequest, "SpinRequest")
}

// otherGameError: a spin for a game the session was not launched for.
var otherGameError = errorx.NewCodeError(errorx.ErrorCodeForbidden, "this session plays another game")

// notDemoError: a demo refill from a player's session.
var notDemoError = errorx.NewCodeError(errorx.ErrorCodeForbidden, "only demo play has demo credits")

func sendError(s realtime.Session, err error, reqID string) {
	code, msg := errorx.GetCode(err), "internal error"
	if code != errorx.ErrorCodeFailure {
		msg = err.Error()
	}
	b, _ := msgpack.Marshal(protocol.Error{Code: code, Message: msg, ReqID: reqID})
	_ = s.SendSync(protocol.TypeError, b)
}

// hello authenticates the first message with a game session token. Latest
// login wins: the player's other sessions, on any node, are kicked before this
// one binds.
//
// Every failure is wrapped in realtime.Terminate: the framework rejects the
// handshake (closing the connection) only for Terminate errors, and would
// otherwise keep an unauthenticated session open.
func (h *wsHandler) hello(ctx realtime.Context) error {
	if err := h.authenticate(ctx); err != nil {
		return realtime.Terminate(err)
	}
	return nil
}

func (h *wsHandler) authenticate(ctx realtime.Context) error {
	s := ctx.Session()
	if ctx.Type() != protocol.TypeHello {
		sendError(s, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "expected Hello"), "")
		return errorx.InvalidRequestError
	}
	var msg protocol.Hello
	if err := msgpack.Unmarshal(ctx.Payload(), &msg); err != nil {
		sendError(s, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "bad Hello"), "")
		return err
	}
	claims, err := h.verifier.Verify(ctx, msg.Token)
	if err != nil {
		// not a player's: maybe a demo session's
		if dc, derr := h.demo.Verify(ctx, msg.Token); derr == nil {
			return h.authenticateDemo(ctx, msg.Token, dc.Subject)
		}
		sendError(s, err, "")
		return err
	}
	uid, err := claims.SubjectID()
	if err != nil {
		sendError(s, errorx.InvalidTokenError, "")
		return err
	}
	game, err := h.games.Game(ctx, msg.Token)
	if err != nil {
		sendError(s, err, "")
		return err
	}
	if _, err := h.notifier.Kick(ctx, uid, protocol.KickDuplicateLogin); err != nil {
		return err
	}
	if err := s.BindIdentity(ctx, notify.Identity(uid)); err != nil {
		return err
	}
	if err := ctx.Hub().JoinGroup(ctx, notify.PlayersGroup, s); err != nil {
		return err
	}
	s.Set(keyUserID, uid)
	s.Set(keyTokenVersion, claims.TokenVersion)
	s.Set(keyGame, game)

	balance, err := h.spins.Balance(ctx, uid)
	if err != nil {
		return err
	}
	states, err := h.spins.State(ctx, uid, game)
	if err != nil {
		return err
	}
	b, err := msgpack.Marshal(protocol.Welcome{UserID: notify.Identity(uid), Balance: balance, GamesState: states,
		ServerTime: time.Now().UnixMilli()})
	if err != nil {
		return err
	}
	return ctx.Reply(protocol.TypeWelcome, b)
}

// authenticateDemo binds a demo session: its own identity (a reload kicks the
// tab it replaces), not in the players group (the online list is of players),
// and a Welcome with the demo wallet.
func (h *wsHandler) authenticateDemo(ctx realtime.Context, token, id string) error {
	s := ctx.Session()
	game, err := h.games.Game(ctx, token)
	if err != nil {
		sendError(s, err, "")
		return err
	}
	identity := notify.DemoIdentity(id)
	if _, err := h.notifier.KickIdentity(ctx, identity, protocol.KickDuplicateLogin); err != nil {
		return err
	}
	if err := s.BindIdentity(ctx, identity); err != nil {
		return err
	}
	s.Set(keyDemo, id)
	s.Set(keyGame, game)
	balance, states, err := h.spins.DemoBalance(ctx, id, game)
	if err != nil {
		sendError(s, err, "")
		return err
	}
	b, err := msgpack.Marshal(protocol.Welcome{Balance: balance, GamesState: states, ServerTime: time.Now().UnixMilli(), Demo: true})
	if err != nil {
		return err
	}
	return ctx.Reply(protocol.TypeWelcome, b)
}

// demoID returns the demo wallet of a demo session, "" for a player's.
func demoID(s realtime.Session) string {
	v, _ := s.Get(keyDemo)
	id, _ := v.(string)
	return id
}

func (h *wsHandler) ping(ctx realtime.Context) error { return ctx.Reply(protocol.TypePong, nil) }

// stillValid reports whether the token the session logged in with has not
// been revoked since (ban, password change): a WebSocket outlives the 15-minute
// access token, so revocation is re-checked before money moves.
func (h *wsHandler) stillValid(ctx context.Context, s realtime.Session) (uint64, bool) {
	uidV, _ := s.Get(keyUserID)
	tvV, _ := s.Get(keyTokenVersion)
	uid, _ := uidV.(uint64)
	tv, _ := tvV.(uint32)
	current, found, err := h.versions.GetVersion(ctx, notify.Identity(uid))
	if err != nil {
		h.logger.Warn("read token version", zap.Error(err))
		return uid, false // fail closed
	}
	return uid, found && current == tv
}

func (h *wsHandler) spin(ctx realtime.Context) error {
	s := ctx.Session()
	var req protocol.SpinRequest
	if err := msgpack.Unmarshal(ctx.Payload(), &req); err != nil {
		sendError(s, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "bad SpinRequest"), "")
		return nil
	}
	if id := demoID(s); id != "" {
		return h.demoSpin(ctx, id, req)
	}
	uid, ok := h.stillValid(ctx, s)
	if !ok {
		sendError(s, errorx.InvalidTokenError, req.ReqID)
		return realtime.Terminate(errorx.InvalidTokenError)
	}
	if g, _ := s.Get(keyGame); req.GameCode != g {
		sendError(s, otherGameError, req.ReqID)
		return nil
	}
	res, err := h.spins.Spin(ctx, uid, req)
	if err != nil {
		if errorx.GetCode(err) == errorx.ErrorCodeFailure {
			h.logger.Error("spin", zap.Uint64("user", uid), zap.String("req_id", req.ReqID), zap.Error(err))
		}
		sendError(s, err, req.ReqID)
		return nil
	}
	b, err := msgpack.Marshal(res)
	if err != nil {
		return err
	}
	return ctx.Reply(protocol.TypeSpinResult, b)
}

// demoSpin plays a spin of demo session id: a wallet gone (expired) ends the
// session like a revoked token.
func (h *wsHandler) demoSpin(ctx realtime.Context, id string, req protocol.SpinRequest) error {
	s := ctx.Session()
	if g, _ := s.Get(keyGame); req.GameCode != g {
		sendError(s, otherGameError, req.ReqID)
		return nil
	}
	res, err := h.spins.DemoSpin(ctx, id, req)
	if err != nil {
		sendError(s, err, req.ReqID)
		switch errorx.GetCode(err) {
		case errorx.ErrorCodeInvalidToken:
			return realtime.Terminate(err)
		case errorx.ErrorCodeFailure:
			h.logger.Error("demo spin", zap.String("req_id", req.ReqID), zap.Error(err))
		}
		return nil
	}
	b, err := msgpack.Marshal(res)
	if err != nil {
		return err
	}
	return ctx.Reply(protocol.TypeSpinResult, b)
}

// demoRefill restores the demo credits of a demo session that ran out.
func (h *wsHandler) demoRefill(ctx realtime.Context) error {
	s := ctx.Session()
	id := demoID(s)
	if id == "" {
		sendError(s, notDemoError, "")
		return nil
	}
	balance, err := h.spins.DemoRefill(ctx, id)
	if err != nil {
		sendError(s, err, "")
		if errorx.GetCode(err) == errorx.ErrorCodeInvalidToken {
			return realtime.Terminate(err)
		}
		return nil
	}
	b, err := msgpack.Marshal(protocol.BalanceUpdate{Balance: balance, Reason: protocol.ReasonDemoRefill})
	if err != nil {
		return err
	}
	return ctx.Reply(protocol.TypeBalanceUpdate, b)
}
