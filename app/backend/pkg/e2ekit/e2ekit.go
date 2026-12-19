// Package e2ekit holds what the services' end-to-end tests (built with the
// e2e tag, run against the docker compose stack) share: the stack's URLs and
// secrets, JSON calls that decode the API envelope, Mailpit, and signed-up
// players.
//
// AUTH_URL (http://localhost:8081), AUTH_GRPC_ADDR (127.0.0.1:9081),
// GAME_GRPC_ADDR (127.0.0.1:9082), PAYMENT_GRPC_ADDR (127.0.0.1:9086),
// PLATFORM_GRPC_ADDR (127.0.0.1:9087), PLATFORM_URL (http://localhost:8087), MAILPIT_URL (http://127.0.0.1:8025)
// and SECRETS_DIR (<repo>/.secrets) can be overridden. Each service's tests
// add their own URLs with Env.
package e2ekit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"
	"slotdemo/pkg/providerapi"

	"github.com/stretchr/testify/require"
)

var (
	AuthURL     = Env("AUTH_URL", "http://localhost:8081")
	PlatformURL = Env("PLATFORM_URL", "http://localhost:8087")
	MailpitURL  = Env("MAILPIT_URL", "http://127.0.0.1:8025")
	// SecretsDir defaults to the repository's .secrets, relative to a
	// service's e2e directory (app/backend/<service>/e2e).
	SecretsDir = Env("SECRETS_DIR", "../../../../.secrets")

	// HTTP is the client of every call. It does not follow redirects, so
	// tests can check them.
	HTTP = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}

	// CodeRe matches a 6-digit mail code.
	CodeRe = regexp.MustCompile(`\b(\d{6})\b`)
)

// Env returns the environment variable k, or def when it is unset or empty.
func Env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// Secret returns the trimmed content of the secret file name in SecretsDir.
func Secret(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(SecretsDir, name))
	require.NoError(t, err, "read secret %s", name)
	return strings.TrimSpace(string(b))
}

// Internal returns the internal token as the old X-Internal-Token header,
// for checking that no internal HTTP route is left: the internal APIs are
// gRPC only, and even with the token an /internal path is 404.
func Internal(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{"X-Internal-Token": Secret(t, "internal.token")}
}

// Bearer returns the Authorization header of tok.
func Bearer(tok string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + tok}
}

// ------------------------------------------------------------------ HTTP

// Resp is a decoded answer.
type Resp struct {
	Status int
	Data   json.RawMessage
	Error  struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	Page struct {
		Total int64 `json:"total"`
	}
	Raw []byte // the whole body
}

// Into decodes the envelope's data into v.
func (r Resp) Into(t *testing.T, v any) {
	t.Helper()
	require.NoError(t, json.Unmarshal(r.Data, v), "decode: %s", r.Raw)
}

// Map returns the envelope's data as a JSON object.
func (r Resp) Map(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	r.Into(t, &m)
	return m
}

// Call sends body (when not nil) as JSON, or a []byte as it is, and decodes
// the envelope of the answer.
func Call(t *testing.T, method, url string, body any, headers map[string]string) Resp {
	t.Helper()
	var rd io.Reader
	ctype := "application/json"
	if raw, ok := body.([]byte); ok {
		rd, ctype = bytes.NewReader(raw), "application/octet-stream"
	} else if body != nil {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, rd)
	require.NoError(t, err)
	req.Header.Set("Content-Type", ctype)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := HTTP.Do(req)
	require.NoError(t, err, "%s %s", method, url)
	defer res.Body.Close()
	out := Resp{Status: res.StatusCode}
	out.Raw, _ = io.ReadAll(res.Body)
	var env struct {
		Data  json.RawMessage `json:"data"`
		Error json.RawMessage `json:"error"`
		Page  json.RawMessage `json:"page"`
	}
	_ = json.Unmarshal(out.Raw, &env)
	out.Data = env.Data
	_ = json.Unmarshal(env.Error, &out.Error)
	_ = json.Unmarshal(env.Page, &out.Page)
	return out
}

// ------------------------------------------------------------------ Mailpit

// WaitMail waits up to 10 seconds for the newest mail to `to` whose subject
// contains subject (any subject when empty) and returns its text body.
func WaitMail(t *testing.T, to, subject string) string {
	t.Helper()
	q := url.QueryEscape(fmt.Sprintf(`to:"%s"`, to))
	var text string
	require.Eventually(t, func() bool {
		var ok bool
		text, ok = findMail(q, subject)
		return ok
	}, 10*time.Second, 300*time.Millisecond, "no %q mail for %s", subject, to)
	return text
}

func findMail(query, subject string) (string, bool) {
	res, err := HTTP.Get(MailpitURL + "/api/v1/search?query=" + query)
	if err != nil {
		return "", false
	}
	defer res.Body.Close()
	var list struct {
		Messages []struct {
			ID      string `json:"ID"`
			Subject string `json:"Subject"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
		return "", false
	}
	for _, m := range list.Messages { // newest first
		if !strings.Contains(m.Subject, subject) {
			continue
		}
		r2, err := HTTP.Get(MailpitURL + "/api/v1/message/" + m.ID)
		if err != nil {
			return "", false
		}
		defer r2.Body.Close()
		var msg struct{ Text string }
		if err := json.NewDecoder(r2.Body).Decode(&msg); err != nil {
			return "", false
		}
		return msg.Text, true
	}
	return "", false
}

// MailCode returns the 6-digit code of the newest matching mail (see WaitMail).
func MailCode(t *testing.T, to, subject string) string {
	t.Helper()
	code := CodeRe.FindString(WaitMail(t, to, subject))
	require.NotEmpty(t, code, "no code in %q mail for %s", subject, to)
	return code
}

// UniqueEmail returns a fresh address on the reserved example.test domain.
func UniqueEmail(tag string) string {
	return fmt.Sprintf("e2e-%s-%d@example.test", tag, time.Now().UnixNano())
}

// ------------------------------------------------------------------ players

// Player is a verified, signed-in player.
type Player struct {
	ID     string
	Email  string
	Access string // auth's access token
}

// Password is the password of every player NewPlayer signs up.
const Password = "Passw0rd!"

// NewPlayer signs up and verifies a player through auth and Mailpit; tag
// names the test suite in the address.
func NewPlayer(t *testing.T, tag string) Player {
	t.Helper()
	email := UniqueEmail(tag)
	resp := Call(t, "POST", AuthURL+"/api/auth/v1/register", map[string]any{"email": email, "password": Password, "nickname": "Player"}, nil)
	require.Equal(t, 202, resp.Status, "%s", resp.Raw)
	code := MailCode(t, email, "")
	r := Call(t, "POST", AuthURL+"/api/auth/v1/register/verify", map[string]any{"email": email, "password": Password, "code": code}, nil)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var tokens struct {
		AccessToken string `json:"access_token"`
	}
	r.Into(t, &tokens)
	me := Call(t, "GET", AuthURL+"/api/auth/v1/me", nil, Bearer(tokens.AccessToken))
	require.Equal(t, 200, me.Status, "%s", me.Raw)
	var u struct{ ID string }
	me.Into(t, &u)
	return Player{ID: u.ID, Email: email, Access: tokens.AccessToken}
}

// Balance reads the player's wallet from platform, which owns the wallets.
func Balance(t *testing.T, p Player) int64 {
	t.Helper()
	r := Call(t, "GET", PlatformURL+"/api/platform/v1/wallet", nil, Bearer(p.Access))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var w struct{ Balance int64 }
	r.Into(t, &w)
	return w.Balance
}

// ------------------------------------------------------------------ providers

// Provider is a game provider calling platform's provider API
// (docs/13-provider-integration.md), every request signed with its secret.
type Provider struct {
	Code   string
	Secret string
}

// SlotDemo is the stack's own provider, onboarded by platform-onboard with
// the secret game signs with.
func SlotDemo(t *testing.T) Provider {
	t.Helper()
	return Provider{Code: "slotdemo", Secret: Secret(t, "provider-slotdemo.key")}
}

// NewProvider adds a provider of the test's own, with a secret platform
// makes, and removes it (with its games) afterwards.
func NewProvider(t *testing.T) Provider {
	t.Helper()
	code := fmt.Sprintf("e2e-p%d", time.Now().UnixNano()%1e12)
	ctx := context.Background()
	providers, games := PlatformProviders(t), PlatformGames(t)
	_, err := providers.PutProvider(ctx, &platformv1.PutProviderRequest{Code: code, Name: "E2E Provider",
		Status: platformv1.ProviderStatus_PROVIDER_STATUS_ACTIVE})
	require.NoError(t, err)
	s, err := providers.SetProviderSecret(ctx, &platformv1.SetProviderSecretRequest{Code: code})
	require.NoError(t, err)
	p := Provider{Code: code, Secret: s.GetSecret()}
	t.Cleanup(func() {
		if list, err := games.ListGames(ctx, &platformv1.ListGamesRequest{}); err == nil {
			for _, g := range list.GetGames() {
				if g.GetProvider() == code {
					_, _ = games.DeleteGame(ctx, &platformv1.DeleteGameRequest{Code: g.GetCode()})
				}
			}
		}
		_, _ = providers.DeleteProvider(ctx, &platformv1.DeleteProviderRequest{Code: code})
	})
	return p
}

// Call signs and sends a call to the provider API; path follows
// providerapi.PathPrefix. body is JSON, or a []byte sent as it is.
func (p Provider) Call(t *testing.T, method, path string, body any) Resp {
	t.Helper()
	raw, isRaw := body.([]byte)
	if body != nil && !isRaw {
		b, err := json.Marshal(body) // Call marshals body again: the same bytes
		require.NoError(t, err)
		raw = b
	}
	full := providerapi.PathPrefix + path
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	return Call(t, method, PlatformURL+full, body, map[string]string{
		providerapi.HeaderProvider:  p.Code,
		providerapi.HeaderTimestamp: ts,
		providerapi.HeaderSignature: providerapi.Sign(p.Secret, p.Code, ts, method, full, raw),
	})
}

// AddGame registers a game of the provider's and lists it (active, launched
// at launchURL), as onboarding does. NewProvider's cleanup removes it.
func (p Provider) AddGame(t *testing.T, launchURL string) string {
	t.Helper()
	code := fmt.Sprintf("e2e-g%d", time.Now().UnixNano()%1e12)
	resp := p.Call(t, "PUT", "/games/"+code, map[string]any{"name": "E2E Game", "launch_url": launchURL})
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	_, err := PlatformGames(t).PutGame(context.Background(), &platformv1.PutGameRequest{Code: code, Provider: p.Code,
		Name: "E2E Game", Status: platformv1.GameStatus_GAME_STATUS_ACTIVE, Sort: 99, LaunchUrl: launchURL})
	require.NoError(t, err)
	return code
}

// Launch opens the game for the player and redeems the launch token as the
// provider, which links the player to it. It returns the redeemed ticket.
func (p Provider) Launch(t *testing.T, player Player, game string) map[string]any {
	t.Helper()
	r := Call(t, "POST", PlatformURL+"/api/platform/v1/games/"+game+"/launch", map[string]any{"lang": "en"}, Bearer(player.Access))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var v struct{ URL string }
	r.Into(t, &v)
	u, err := url.Parse(v.URL)
	require.NoError(t, err)
	r = p.Call(t, "POST", "/launch/redeem", map[string]any{"token": u.Query().Get("launch")})
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	return r.Map(t)
}
