//go:build e2e

// End-to-end tests of the platform service against a running stack
// (task docker:up):
//
//	task platform:e2e
//
// AUTH_URL (http://localhost:8081), PLATFORM_URL (http://localhost:8087),
// MAILPIT_URL (http://127.0.0.1:8025) and SECRETS_DIR (<repo>/.secrets) can
// be overridden.
package e2e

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
	authURL     = env("AUTH_URL", "http://localhost:8081")
	platformURL = env("PLATFORM_URL", "http://localhost:8087")
	mailpitURL  = env("MAILPIT_URL", "http://127.0.0.1:8025")
	secretsDir  = env("SECRETS_DIR", "../../../../.secrets") // relative to platform/e2e
	httpClient  = &http.Client{Timeout: 15 * time.Second}
	codeRe      = regexp.MustCompile(`\b(\d{6})\b`)
)

const (
	credit      = 100   // cents
	signupBonus = 10000 * credit
	game        = "cosmic-cascade"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func secret(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(secretsDir, name))
	if err != nil {
		t.Fatalf("read secret %s: %v", name, err)
	}
	return strings.TrimSpace(string(b))
}

// ------------------------------------------------------------------ HTTP

type resp struct {
	Status int
	Data   json.RawMessage
	Error  struct {
		Code string `json:"code"`
	}
	Page struct {
		Total int64 `json:"total"`
	}
	raw []byte
}

func (r resp) into(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.Data, v); err != nil {
		t.Fatalf("decode %s: %v", r.raw, err)
	}
}

func call(t *testing.T, method, url string, body any, headers map[string]string) resp {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, rd)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer res.Body.Close()
	out := resp{Status: res.StatusCode}
	out.raw, _ = io.ReadAll(res.Body)
	var env struct {
		Data  json.RawMessage `json:"data"`
		Error json.RawMessage `json:"error"`
		Page  json.RawMessage `json:"page"`
	}
	_ = json.Unmarshal(out.raw, &env)
	out.Data = env.Data
	_ = json.Unmarshal(env.Error, &out.Error)
	_ = json.Unmarshal(env.Page, &out.Page)
	return out
}

func expect(t *testing.T, r resp, status int, code string) {
	t.Helper()
	if r.Status != status || (code != "" && r.Error.Code != code) {
		t.Fatalf("want %d %s, got %d %s", status, code, r.Status, r.raw)
	}
}

func bearer(tok string) map[string]string { return map[string]string{"Authorization": "Bearer " + tok} }

func internal(t *testing.T) map[string]string {
	return map[string]string{"X-Internal-Token": secret(t, "internal.token")}
}

// ------------------------------------------------------------------ players

type player struct {
	ID     string
	Access string
}

// newPlayer registers and verifies a player through auth and Mailpit.
func newPlayer(t *testing.T) player {
	t.Helper()
	email := fmt.Sprintf("e2e-platform-%d@example.test", time.Now().UnixNano())
	pw := "Passw0rd!"
	expect(t, call(t, "POST", authURL+"/api/auth/v1/register", map[string]any{"email": email, "password": pw, "nickname": "Player"}, nil), 202, "")
	code := mailCode(t, email)
	r := call(t, "POST", authURL+"/api/auth/v1/register/verify", map[string]any{"email": email, "password": pw, "code": code}, nil)
	expect(t, r, 200, "")
	var tokens struct {
		AccessToken string `json:"access_token"`
	}
	r.into(t, &tokens)
	me := call(t, "GET", authURL+"/api/auth/v1/me", nil, bearer(tokens.AccessToken))
	var u struct{ ID string }
	me.into(t, &u)
	return player{ID: u.ID, Access: tokens.AccessToken}
}

func mailCode(t *testing.T, to string) string {
	t.Helper()
	q := url.QueryEscape(fmt.Sprintf(`to:"%s"`, to))
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		res, err := httpClient.Get(mailpitURL + "/api/v1/search?query=" + q)
		if err == nil {
			var list struct {
				Messages []struct {
					ID string `json:"ID"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(res.Body).Decode(&list)
			res.Body.Close()
			if len(list.Messages) > 0 {
				r2, err := httpClient.Get(mailpitURL + "/api/v1/message/" + list.Messages[0].ID)
				if err == nil {
					var msg struct{ Text string }
					_ = json.NewDecoder(r2.Body).Decode(&msg)
					r2.Body.Close()
					if c := codeRe.FindString(msg.Text); c != "" {
						return c
					}
				}
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("no verification mail for %s", to)
	return ""
}

// ------------------------------------------------------------------ wallet

type wallet struct {
	UserID  string `json:"user_id"`
	Balance int64  `json:"balance"`
}

type entry struct {
	ID           string `json:"id"`
	UserID       string `json:"user_id"`
	Type         string `json:"type"`
	Amount       int64  `json:"amount"`
	BalanceAfter int64  `json:"balance_after"`
	RefType      string `json:"ref_type"`
	RefID        string `json:"ref_id"`
}

type settled struct {
	Balance  int64  `json:"balance"`
	BetEntry string `json:"bet_entry_id"`
	WinEntry string `json:"win_entry_id"`
}

func balance(t *testing.T, p player) int64 {
	t.Helper()
	r := call(t, "GET", platformURL+"/api/platform/v1/wallet", nil, bearer(p.Access))
	expect(t, r, 200, "")
	var w wallet
	r.into(t, &w)
	return w.Balance
}

func ledger(t *testing.T, p player, query string) ([]entry, int64) {
	t.Helper()
	r := call(t, "GET", platformURL+"/api/platform/v1/wallet/ledger?"+query, nil, bearer(p.Access))
	expect(t, r, 200, "")
	var list []entry
	r.into(t, &list)
	return list, r.Page.Total
}

func settleBody(p player, round string, bet, win int64) map[string]any {
	return map[string]any{"user_id": p.ID, "game_code": game, "round_id": round, "bet": bet, "win": win}
}

func settle(t *testing.T, body map[string]any) resp {
	t.Helper()
	return call(t, "POST", platformURL+"/internal/v1/rounds/settle", body, internal(t))
}

func roundID() string { return fmt.Sprintf("e2e-%d", time.Now().UnixNano()) }
