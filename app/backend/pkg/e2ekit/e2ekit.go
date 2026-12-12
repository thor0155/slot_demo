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
	"strings"
	"testing"
	"time"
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

// Call sends body (when not nil) as JSON and decodes the envelope of the answer.
func Call(t *testing.T, method, url string, body any, headers map[string]string) Resp {
	t.Helper()
	var rd io.Reader
	if body != nil {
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
	req.Header.Set("Content-Type", "application/json")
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
