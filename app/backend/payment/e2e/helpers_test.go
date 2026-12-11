//go:build e2e

// End-to-end tests of the payment service against a running stack
// (task docker:up):
//
//	task payment:e2e
//
// AUTH_URL (http://localhost:8081), PLATFORM_URL (http://localhost:8087),
// PAYMENT_URL (http://localhost:8086), MAILPIT_URL (http://127.0.0.1:8025)
// and SECRETS_DIR (<repo>/.secrets) can be overridden.
package e2e

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	authURL     = env("AUTH_URL", "http://localhost:8081")
	platformURL = env("PLATFORM_URL", "http://localhost:8087")
	paymentURL  = env("PAYMENT_URL", "http://localhost:8086")
	mailpitURL  = env("MAILPIT_URL", "http://127.0.0.1:8025")
	secretsDir  = env("SECRETS_DIR", "../../../../.secrets") // relative to payment/e2e
	httpClient  = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	codeRe = regexp.MustCompile(`\b(\d{6})\b`)
)

const credit = 100 // cents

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

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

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
	email := fmt.Sprintf("e2e-pay-%d@example.test", time.Now().UnixNano())
	pw := "Passw0rd!"
	expect(t, call(t, "POST", authURL+"/api/auth/v1/register", map[string]any{"email": email, "password": pw, "nickname": "Payer"}, nil), 202, "")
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

// balance reads the player's wallet from the platform service (it owns wallets).
func balance(t *testing.T, p player) int64 {
	t.Helper()
	r := call(t, "GET", platformURL+"/api/platform/v1/wallet", nil, bearer(p.Access))
	expect(t, r, 200, "")
	var w struct{ Balance int64 }
	r.into(t, &w)
	return w.Balance
}

// ------------------------------------------------------------------ orders

type order struct {
	ID         string
	PackCode   string `json:"pack_code"`
	Amount     int64
	Credits    int64
	Status     string
	PayURL     string     `json:"pay_url"`
	PaidAt     *time.Time `json:"paid_at"`
	CreditedAt *time.Time `json:"credited_at"`
}

func createOrder(t *testing.T, p player, pack string) order {
	t.Helper()
	r := call(t, "POST", paymentURL+"/api/payment/v1/orders", map[string]any{"pack": pack}, bearer(p.Access))
	expect(t, r, 201, "")
	var o order
	r.into(t, &o)
	return o
}

func getOrder(t *testing.T, p player, id string) order {
	t.Helper()
	r := call(t, "GET", paymentURL+"/api/payment/v1/orders/"+id, nil, bearer(p.Access))
	expect(t, r, 200, "")
	var o order
	r.into(t, &o)
	return o
}

// waitStatus polls the order until it has status want.
func waitStatus(t *testing.T, p player, id, want string, within time.Duration) order {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		o := getOrder(t, p, id)
		if o.Status == want {
			return o
		}
		if time.Now().After(deadline) {
			t.Fatalf("order %s: status %q, want %q", id, o.Status, want)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// notify sends a provider callback signed like the mock provider does
// (HMAC-SHA256 over the sorted parameters). key "" uses the real secret.
func notify(t *testing.T, orderID string, amount int64, status, key string) (int, string) {
	t.Helper()
	if key == "" {
		key = secret(t, "payment-mock.key")
	}
	v := url.Values{"order_id": {orderID}, "amount": {itoa(amount)}, "status": {status}, "trade_no": {"E2E" + itoa(time.Now().UnixNano())}}
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, len(keys))
	for i, k := range keys {
		pairs[i] = k + "=" + v.Get(k)
	}
	h := hmac.New(sha256.New, []byte(key))
	h.Write([]byte(strings.Join(pairs, "&")))
	v.Set("sig", hex.EncodeToString(h.Sum(nil)))
	res, err := httpClient.PostForm(paymentURL+"/api/payment/v1/mock/notify", v)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func get(t *testing.T, u string) (int, string) {
	t.Helper()
	res, err := httpClient.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func postForm(t *testing.T, u string, v url.Values) *http.Response {
	t.Helper()
	res, err := httpClient.PostForm(u, v)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res
}

// depositEntries returns the player's deposit ledger entries in platform.
func depositEntries(t *testing.T, h map[string]string, p player) []ledgerEntry {
	t.Helper()
	r := call(t, "GET", platformURL+"/internal/v1/ledger?user_id="+p.ID+"&type=deposit", nil, h)
	expect(t, r, 200, "")
	var list []ledgerEntry
	r.into(t, &list)
	return list
}

type ledgerEntry struct {
	Amount  int64
	RefType string `json:"ref_type"`
	RefID   string `json:"ref_id"`
	Remark  string
}
