// Package upstream calls the internal APIs of the services that own the
// members (auth), rounds and online players (game), top-up orders, the cash
// report and reconciliation (payment), and wallets, ledger, catalog,
// providers and the game reports (platform), all over gRPC
// (docs/07-protocol.md#internal-grpc-apis); the game icons are read from
// platform's public HTTP API, as the lobby reads them. admin never reads their databases
// (docs/04-admin-service.md).
package upstream

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"slotdemo/admin/internal/config"
	authv1 "slotdemo/pkg/pb/slotdemo/auth/v1"
	gamev1 "slotdemo/pkg/pb/slotdemo/game/v1"
	paymentv1 "slotdemo/pkg/pb/slotdemo/payment/v1"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/grpcx"
	"github.com/thor0155/go-framework/httpx"
	"github.com/thor0155/go-framework/metrics"
	"github.com/thor0155/go-framework/obj"
	"github.com/thor0155/go-framework/security"
	"github.com/thor0155/go-framework/tracing"
)

var ProvideSet = wire.NewSet(New, ProvideObjects)

// Page is the paging of a list answer.
type Page = httpx.Page

// Client reads a service's public HTTP API: platform's game icons. It sends
// no token, as the internal APIs are gRPC only.
type Client struct {
	name    string
	baseURL string
	http    *http.Client
}

// Services are the clients of every service admin calls.
type Services struct {
	Users   authv1.UserServiceClient
	Rounds  gamev1.RoundServiceClient
	Players gamev1.PlayerServiceClient
	Orders  paymentv1.OrderServiceClient
	Reports paymentv1.ReportServiceClient
	Recon   paymentv1.ReconciliationServiceClient

	Wallets       platformv1.WalletServiceClient
	Games         platformv1.GameServiceClient
	Announcements platformv1.AnnouncementServiceClient
	Providers     platformv1.ProviderServiceClient
	GameReports   platformv1.ReportServiceClient
	// Platform is platform's public HTTP API, for the game icons.
	Platform *Client

	conns []*grpcx.ClientConn
}

// New connects to every service; m counts and times the calls, and tr makes
// each a client span that carries the trace to the service.
func New(cfg *config.Config, m *metrics.Registry, tr tracing.GRPCClientBinder) (*Services, error) {
	token, err := security.ReadSecretFile(cfg.InternalTokenFile)
	if err != nil {
		return nil, err
	}
	var conns []*grpcx.ClientConn
	dial := func(name, addr string) (*grpcx.ClientConn, error) {
		cc, err := Dial(name, addr, cfg.UpstreamTimeout, token, grpcx.WithMetrics(m), tr.GRPCDialOption())
		if err != nil {
			for _, c := range conns {
				_ = c.Close(context.Background())
			}
			return nil, err
		}
		conns = append(conns, cc)
		return cc, nil
	}
	auth, err := dial("auth", cfg.AuthGrpcAddr)
	if err != nil {
		return nil, err
	}
	game, err := dial("game", cfg.GameGrpcAddr)
	if err != nil {
		return nil, err
	}
	payment, err := dial("payment", cfg.PaymentGrpcAddr)
	if err != nil {
		return nil, err
	}
	platform, err := dial("platform", cfg.PlatformGrpcAddr)
	if err != nil {
		return nil, err
	}
	return &Services{
		Users:   authv1.NewUserServiceClient(auth),
		Rounds:  gamev1.NewRoundServiceClient(game),
		Players: gamev1.NewPlayerServiceClient(game),
		Orders:  paymentv1.NewOrderServiceClient(payment),
		Reports: paymentv1.NewReportServiceClient(payment),
		Recon:   paymentv1.NewReconciliationServiceClient(payment),

		Wallets:       platformv1.NewWalletServiceClient(platform),
		Games:         platformv1.NewGameServiceClient(platform),
		Announcements: platformv1.NewAnnouncementServiceClient(platform),
		Providers:     platformv1.NewProviderServiceClient(platform),
		GameReports:   platformv1.NewReportServiceClient(platform),
		Platform:      NewClient("platform", cfg.PlatformURL, &http.Client{Timeout: cfg.UpstreamTimeout}),
		conns:         conns,
	}, nil
}

type Objects obj.Objects

// ProvideObjects lists the gRPC connections, so the lifecycle closes them.
func ProvideObjects(s *Services) Objects {
	out := make(Objects, len(s.conns))
	for i, c := range s.conns {
		out[i] = c
	}
	return out
}

// NewClient reads baseURL's public HTTP API with h, sending no token.
func NewClient(name, baseURL string, h *http.Client) *Client {
	return &Client{name: name, baseURL: strings.TrimRight(baseURL, "/"), http: h}
}

// passed are the statuses of a refusal handed on to the admin with its code
// and message: the admin asked for something invalid, missing (an icon, say)
// or too often. Any other refusal is our fault: a 500, never mistaken by the
// admin web for its own session ending (401 or 403).
var passed = map[int]bool{
	http.StatusBadRequest:      true,
	http.StatusNotFound:        true,
	http.StatusTooManyRequests: true,
}

// refusal is a refusal handed on.
type refusal struct {
	error
}

func (r *refusal) Code() errorx.ErrorCode { return r.error.(errorx.CodeError).Code() }

const maxBody = 4 << 20

// Raw is a non-JSON answer passed through as it is (an icon).
type Raw struct {
	Status int
	Header http.Header
	Body   []byte
}

// rawHeaders are the answer headers a Raw keeps.
var rawHeaders = []string{"Content-Type", "ETag", "Cache-Control", "X-Content-Type-Options", "Content-Security-Policy"}

// GetRaw reads path, sending the given request headers (If-None-Match, say),
// and returns a 2xx or 304 answer as it is. Any other answer is an error: a
// refusal handed on (400, 404 or 429 with an error code), or else our fault,
// a 500.
func (c *Client) GetRaw(ctx context.Context, path string, header http.Header) (*Raw, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, errors.Wrapf(err, "%s GET %s", c.name, path)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return nil, errors.Wrapf(err, "%s GET %s: read answer", c.name, path)
	}
	if (res.StatusCode >= 200 && res.StatusCode < 300) || res.StatusCode == http.StatusNotModified {
		out := &Raw{Status: res.StatusCode, Header: http.Header{}, Body: raw}
		for _, h := range rawHeaders {
			if v := res.Header.Get(h); v != "" {
				out.Header.Set(h, v)
			}
		}
		return out, nil
	}
	var env struct {
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if passed[res.StatusCode] && json.Unmarshal(raw, &env) == nil && env.Error != nil && env.Error.Code != "" {
		return nil, &refusal{errorx.NewCodeError(env.Error.Code, env.Error.Message)}
	}
	return nil, errors.Newf("%s GET %s: %d %s", c.name, path, res.StatusCode, snippet(raw))
}

// Refused reports whether err is a refusal handed on from a service.
func Refused(err error) bool {
	var r *refusal
	return errors.As(err, &r)
}

func snippet(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}
