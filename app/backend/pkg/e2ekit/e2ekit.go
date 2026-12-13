// Package e2ekit holds what the services' end-to-end tests (built with the
// e2e tag, run against the docker compose stack) share: the stack's URLs and
// secrets, JSON calls that decode the API envelope, Mailpit, and signed-up
// players.
//
// AUTH_URL (http://localhost:8081), PLATFORM_URL (http://localhost:8087),
// MAILPIT_URL (http://127.0.0.1:8025) and SECRETS_DIR (<repo>/.secrets) can be
// overridden. Each service's tests add their own URLs with Env.
package e2ekit

import (
	"bytes"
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

	"slotdemo/pkg/providerapi"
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
	if err != nil {
		t.Fatalf("read secret %s: %v", name, err)
	}
	return strings.TrimSpace(string(b))
}

// Internal returns the header of service-to-service calls.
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
	if err := json.Unmarshal(r.Data, v); err != nil {
		t.Fatalf("decode %s: %v", r.Raw, err)
	}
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
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", ctype)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := HTTP.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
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

// Expect fails unless r has status and, when code is not empty, error code.
func Expect(t *testing.T, r Resp, status int, code string) {
	t.Helper()
	if r.Status != status || (code != "" && r.Error.Code != code) {
		t.Fatalf("want %d %s, got %d %s", status, code, r.Status, r.Raw)
	}
}

// ------------------------------------------------------------------ Mailpit

// WaitMail waits up to 10 seconds for the newest mail to `to` whose subject
// contains subject (any subject when empty) and returns its text body.
func WaitMail(t *testing.T, to, subject string) string {
	t.Helper()
	q := url.QueryEscape(fmt.Sprintf(`to:"%s"`, to))
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if text, ok := findMail(q, subject); ok {
			return text
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("no %q mail for %s", subject, to)
	return ""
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
	if code == "" {
		t.Fatalf("no code in %q mail for %s", subject, to)
	}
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
	Expect(t, Call(t, "POST", AuthURL+"/api/auth/v1/register", map[string]any{"email": email, "password": Password, "nickname": "Player"}, nil), 202, "")
	code := MailCode(t, email, "")
	r := Call(t, "POST", AuthURL+"/api/auth/v1/register/verify", map[string]any{"email": email, "password": Password, "code": code}, nil)
	Expect(t, r, 200, "")
	var tokens struct {
		AccessToken string `json:"access_token"`
	}
	r.Into(t, &tokens)
	me := Call(t, "GET", AuthURL+"/api/auth/v1/me", nil, Bearer(tokens.AccessToken))
	Expect(t, me, 200, "")
	var u struct{ ID string }
	me.Into(t, &u)
	return Player{ID: u.ID, Email: email, Access: tokens.AccessToken}
}

// Balance reads the player's wallet from platform, which owns the wallets.
func Balance(t *testing.T, p Player) int64 {
	t.Helper()
	r := Call(t, "GET", PlatformURL+"/api/platform/v1/wallet", nil, Bearer(p.Access))
	Expect(t, r, 200, "")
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
	Expect(t, Call(t, "PUT", PlatformURL+"/internal/v1/providers/"+code,
		map[string]any{"name": "E2E Provider", "status": "active"}, Internal(t)), 200, "")
	r := Call(t, "POST", PlatformURL+"/internal/v1/providers/"+code+"/secret", nil, Internal(t))
	Expect(t, r, 200, "")
	var s struct{ Secret string }
	r.Into(t, &s)
	p := Provider{Code: code, Secret: s.Secret}
	t.Cleanup(func() {
		r := Call(t, "GET", PlatformURL+"/internal/v1/games", nil, Internal(t))
		var games []struct{ Code, Provider string }
		_ = json.Unmarshal(r.Data, &games)
		for _, g := range games {
			if g.Provider == code {
				Call(t, "DELETE", PlatformURL+"/internal/v1/games/"+g.Code, nil, Internal(t))
			}
		}
		Call(t, "DELETE", PlatformURL+"/internal/v1/providers/"+code, nil, Internal(t))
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
		if err != nil {
			t.Fatal(err)
		}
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
	Expect(t, p.Call(t, "PUT", "/games/"+code, map[string]any{"name": "E2E Game", "launch_url": launchURL}), 200, "")
	Expect(t, Call(t, "PUT", PlatformURL+"/internal/v1/games/"+code, map[string]any{"provider": p.Code,
		"name": "E2E Game", "status": "active", "sort": 99, "launch_url": launchURL}, Internal(t)), 200, "")
	return code
}

// Launch opens the game for the player and redeems the launch token as the
// provider, which links the player to it. It returns the redeemed ticket.
func (p Provider) Launch(t *testing.T, player Player, game string) map[string]any {
	t.Helper()
	r := Call(t, "POST", PlatformURL+"/api/platform/v1/games/"+game+"/launch", map[string]any{"lang": "en"}, Bearer(player.Access))
	Expect(t, r, 200, "")
	var v struct{ URL string }
	r.Into(t, &v)
	u, err := url.Parse(v.URL)
	if err != nil {
		t.Fatal(err)
	}
	r = p.Call(t, "POST", "/launch/redeem", map[string]any{"token": u.Query().Get("launch")})
	Expect(t, r, 200, "")
	return r.Map(t)
}
