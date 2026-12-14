package monitor

import (
	"context"
	"time"

	"slotdemo/admin/internal/config"
	"slotdemo/admin/internal/protocol"

	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/realtime"
	"github.com/thor0155/go-framework/ticker"
	"github.com/vmihailenco/msgpack/v5"
	"go.uber.org/zap"
)

// Session values of a dashboard.
const (
	KeyViewer    = "viewer"     // *Viewer
	keyCheckedAt = "checked_at" // time.Time: the last Guard.Check
)

// checkEvery is how often an open dashboard's admin is checked again.
const checkEvery = 15 * time.Second

// Pusher sends DashboardTick to the dashboards open on this node, every
// dashboardInterval; each node pushes to its own. It closes a dashboard
// whose admin may no longer watch. It is a lifecycle server.
type Pusher struct {
	*ticker.Loop
	svc    *Service
	guard  *Guard
	hub    realtime.Hub
	logger *zap.Logger
}

func NewPusher(cfg *config.Config, svc *Service, guard *Guard, hub realtime.Hub, logger *zap.Logger) *Pusher {
	p := &Pusher{svc: svc, guard: guard, hub: hub, logger: logger.Named("dashboard-pusher")}
	p.Loop = ticker.New("dashboard-pusher", cfg.DashboardInterval, p.tick)
	return p
}

func (p *Pusher) tick(ctx context.Context) {
	sessions := p.hub.LocalSessions(func(s realtime.Session) bool { return s.InGroup(protocol.DashboardGroup) })
	if len(sessions) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	sessions = p.allowed(ctx, sessions)
	d, err := p.svc.Dashboard(ctx)
	if err != nil {
		p.logger.Warn("dashboard figures", zap.Error(err))
		return
	}
	b, err := msgpack.Marshal(d)
	if err != nil {
		return
	}
	for _, s := range sessions {
		_ = s.Send(protocol.TypeDashboardTick, b) // a full queue drops a tick; the next one follows
	}
}

// allowed checks again the dashboards not checked for checkEvery, closes
// those whose admin may no longer watch, and returns the others. A check
// that fails (Redis or MySQL down) keeps the dashboard open.
func (p *Pusher) allowed(ctx context.Context, sessions []realtime.Session) []realtime.Session {
	out := sessions[:0]
	for _, s := range sessions {
		at, _ := s.Get(keyCheckedAt)
		if t, ok := at.(time.Time); ok && time.Since(t) < checkEvery {
			out = append(out, s)
			continue
		}
		v, _ := s.Get(KeyViewer)
		viewer, _ := v.(*Viewer)
		if viewer == nil {
			s.Close("not signed in")
			continue
		}
		err := p.guard.Check(ctx, viewer)
		if c := errorx.GetCode(err); c == errorx.ErrorCodeInvalidToken || c == errorx.ErrorCodeForbidden {
			SendError(s, err)
			s.Close("signed out")
			continue
		}
		if err != nil {
			p.logger.Warn("check dashboard admin", zap.Error(err))
		} else {
			s.Set(keyCheckedAt, time.Now())
		}
		out = append(out, s)
	}
	return out
}

// Checked marks a dashboard as checked now (at its Hello).
func Checked(s realtime.Session) { s.Set(keyCheckedAt, time.Now()) }

// SendError tells the dashboard why it is refused or closed.
func SendError(s realtime.Session, err error) {
	code, msg := errorx.GetCode(err), "internal error"
	if code != errorx.ErrorCodeFailure {
		msg = err.Error()
	}
	b, _ := msgpack.Marshal(protocol.Error{Code: code, Message: msg})
	_ = s.SendSync(protocol.TypeError, b)
}
