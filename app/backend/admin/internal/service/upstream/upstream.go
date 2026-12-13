// Package upstream calls the internal APIs of the services that own the
// members (auth), records and online players (game), wallets and ledger
// (platform) and top-up orders (payment). admin never reads their databases
// (docs/04-admin-service.md).
package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"slotdemo/admin/internal/config"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
	"github.com/thor0155/go-framework/security"
)

var ProvideSet = wire.NewSet(New)

// Page is the paging of a list answer.
type Page = httpx.Page

// Client calls one service.
type Client struct {
	name    string
	baseURL string
	token   string
	http    *http.Client
}

// Services are the clients of every service admin calls.
type Services struct {
	Auth     *Client
	Game     *Client
	Platform *Client
	Payment  *Client
}

func New(cfg *config.Config) (*Services, error) {
	token, err := security.ReadSecretFile(cfg.InternalTokenFile)
	if err != nil {
		return nil, err
	}
	h := &http.Client{Timeout: cfg.UpstreamTimeout}
	c := func(name, base string) *Client {
		return &Client{name: name, baseURL: strings.TrimRight(base, "/"), token: token, http: h}
	}
	return &Services{
		Auth:     c("auth", cfg.AuthInternalURL),
		Game:     c("game", cfg.GameInternalURL),
		Platform: c("platform", cfg.PlatformInternalURL),
		Payment:  c("payment", cfg.PaymentInternalURL),
	}, nil
}

// NewClient is for tests.
func NewClient(name, baseURL, token string, h *http.Client) *Client {
	return &Client{name: name, baseURL: strings.TrimRight(baseURL, "/"), token: token, http: h}
}

// passed are the statuses of a refusal handed on to the admin with its code
// and message: the admin asked for something invalid, missing, in conflict
// (InsufficientBalance, say) or too often. Any other refusal (401 or 403 for
// a wrong internal token) is our fault: a 500, never mistaken by the admin
// web for its own session ending. The pkg/apierr codes are registered with
// the same statuses here.
var passed = map[int]bool{
	http.StatusBadRequest:      true,
	http.StatusNotFound:        true,
	http.StatusConflict:        true,
	http.StatusTooManyRequests: true,
}

// refusal is a refusal handed on.
type refusal struct {
	error
	status int
}

func (r *refusal) Code() errorx.ErrorCode { return r.error.(errorx.CodeError).Code() }

const maxBody = 4 << 20

// Get reads path with the query and decodes the answer's data into out; the
// page is there for a list answer, nil otherwise.
func (c *Client) Get(ctx context.Context, path string, query url.Values, out any) (*Page, error) {
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	return c.Do(ctx, http.MethodGet, path, nil, out)
}

// Do sends body (when not nil) as JSON and decodes the answer's data into
// out (when not nil). A 4xx answer is the service's refusal: nothing was
// applied. Any other error leaves the outcome unknown.
func (c *Client) Do(ctx context.Context, method, path string, body, out any) (*Page, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rd)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	req.Header.Set(httpx.InternalTokenHeader, c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, errors.Wrapf(err, "%s %s %s", c.name, method, path)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return nil, errors.Wrapf(err, "%s %s %s: read answer", c.name, method, path)
	}
	var env struct {
		Data  json.RawMessage `json:"data"`
		Page  *Page           `json:"page"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	envErr := json.Unmarshal(raw, &env)
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		if envErr != nil {
			return nil, errors.Wrapf(envErr, "%s %s %s: decode answer", c.name, method, path)
		}
		if out != nil {
			if err := json.Unmarshal(env.Data, out); err != nil {
				return nil, errors.Wrapf(err, "%s %s %s: decode data", c.name, method, path)
			}
		}
		return env.Page, nil
	case passed[res.StatusCode] && envErr == nil && env.Error != nil && env.Error.Code != "":
		return nil, &refusal{errorx.NewCodeError(env.Error.Code, env.Error.Message), res.StatusCode}
	default:
		return nil, errors.Newf("%s %s %s: %d %s", c.name, method, path, res.StatusCode, snippet(raw))
	}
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
