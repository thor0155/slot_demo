package handler

import (
	"strconv"
	"time"

	"slotdemo/admin/internal/protocol"
	"slotdemo/admin/internal/service/monitor"

	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/realtime"
	"github.com/vmihailenco/msgpack/v5"
)

// wsHandler serves the live dashboard's WebSocket (docs/07-protocol.md#admin-web-opcodes).
type wsHandler struct {
	guard *monitor.Guard
}

func NewWSHandler(g *monitor.Guard) *wsHandler { return &wsHandler{guard: g} }

func (h *wsHandler) Register(r *realtime.Router) {
	r.OnConnected(h.hello)
	r.OnStream(protocol.TypePing, h.ping)
}

// hello admits the dashboard with the admin's access token, as the HTTP API
// would, and joins it to the dashboards. Every failure is wrapped in
// realtime.Terminate, which closes the connection.
func (h *wsHandler) hello(ctx realtime.Context) error {
	s := ctx.Session()
	if ctx.Type() != protocol.TypeHello {
		monitor.SendError(s, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "expected Hello"))
		return realtime.Terminate(errorx.InvalidRequestError)
	}
	var msg protocol.Hello
	if err := msgpack.Unmarshal(ctx.Payload(), &msg); err != nil {
		monitor.SendError(s, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "bad Hello"))
		return realtime.Terminate(err)
	}
	v, err := h.guard.Admit(ctx, msg.Token)
	if err != nil {
		monitor.SendError(s, err)
		return realtime.Terminate(err)
	}
	id := strconv.FormatUint(v.AdminID, 10)
	if err := s.BindIdentity(ctx, "admin:"+id); err != nil {
		return realtime.Terminate(err)
	}
	s.Set(monitor.KeyViewer, v)
	monitor.Checked(s)
	b, err := msgpack.Marshal(protocol.Welcome{AdminID: id, ServerTime: time.Now().UnixMilli()})
	if err != nil {
		return realtime.Terminate(err)
	}
	if err := ctx.Reply(protocol.TypeWelcome, b); err != nil {
		return realtime.Terminate(err)
	}
	// joined last: no tick or round reaches the dashboard before Welcome
	if err := ctx.Hub().JoinGroup(ctx, protocol.DashboardGroup, s); err != nil {
		return realtime.Terminate(err)
	}
	return nil
}

func (h *wsHandler) ping(ctx realtime.Context) error { return ctx.Reply(protocol.TypePong, nil) }
