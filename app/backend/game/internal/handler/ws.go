package handler

import (
	"context"
	"time"

	"slotdemo/game/internal/protocol"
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
)

// wsHandler serves the player WebSocket (docs/07-protocol.md).
type wsHandler struct {
	verifier *authx.Verifier
	games    *infra.SessionGames
	versions authx.TokenVersionStore
	spins    *spins.Service
	notifier *notify.Notifier
	logger   *zap.Logger
}

func NewWSHandler(v *authx.Verifier, sg *infra.SessionGames, versions authx.TokenVersionStore, sp *spins.Service,
	n *notify.Notifier, logger *zap.Logger) *wsHandler {
	return &wsHandler{verifier: v, games: sg, versions: versions, spins: sp, notifier: n, logger: logger.Named("ws")}
}

func (h *wsHandler) Register(r *realtime.Router) {
	r.OnConnected(h.hello)
	r.OnStream(protocol.TypePing, h.ping)
	r.OnStream(protocol.TypeSpinRequest, h.spin)
	// a spin is a trace of its own: the debit and credit calls to platform,
	// the statements and the round.closed event join it (pings are not traced)
	r.Trace(protocol.TypeSpinRequest, "SpinRequest")
}

// otherGameError: a spin for a game the session was not launched for.
var otherGameError = errorx.NewCodeError(errorx.ErrorCodeForbidden, "this session plays another game")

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
