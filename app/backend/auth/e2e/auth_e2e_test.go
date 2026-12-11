//go:build e2e

// End-to-end tests against a running stack (task docker:up):
//
//	task auth:e2e
//
// AUTH_URL (default http://localhost:8081), MAILPIT_URL (http://127.0.0.1:8025)
// and INTERNAL_TOKEN_FILE (<repo>/.secrets/internal.token) can be overridden.
package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thor0155/go-framework/security"
)

var (
	authURL    = env("AUTH_URL", "http://localhost:8081")
	mailpitURL = env("MAILPIT_URL", "http://127.0.0.1:8025")
	tokenFile  = env("INTERNAL_TOKEN_FILE", "../../../../.secrets/internal.token") // relative to auth/e2e
	httpClient = &http.Client{Timeout: 15 * time.Second}
	codeRe     = regexp.MustCompile(`\b(\d{6})\b`)
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

type resp struct {
	Status int
	Data   map[string]any
	Error  struct {
		Code string `json:"code"`
	}
	raw []byte
}

func call(t *testing.T, method, path string, body any, headers map[string]string) resp {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, authURL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	out := resp{Status: res.StatusCode}
	out.raw, _ = io.ReadAll(res.Body)
	var env struct {
		Data  json.RawMessage `json:"data"`
		Error json.RawMessage `json:"error"`
	}
	_ = json.Unmarshal(out.raw, &env)
	_ = json.Unmarshal(env.Data, &out.Data)
	_ = json.Unmarshal(env.Error, &out.Error)
	return out
}

func bearer(tok string) map[string]string { return map[string]string{"Authorization": "Bearer " + tok} }

func expect(t *testing.T, r resp, status int, code string) {
	t.Helper()
	if r.Status != status || (code != "" && r.Error.Code != code) {
		t.Fatalf("want %d %s, got %d %s", status, code, r.Status, r.raw)
	}
}

// waitMail waits for the newest mail to `to` whose subject contains subject
// and returns its text body.
func waitMail(t *testing.T, to, subject string) string {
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
	res, err := httpClient.Get(mailpitURL + "/api/v1/search?query=" + query)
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
		r2, err := httpClient.Get(mailpitURL + "/api/v1/message/" + m.ID)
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

// mailCode returns the 6-digit code of the newest matching mail.
func mailCode(t *testing.T, to, subject string) string {
	t.Helper()
	code := codeRe.FindString(waitMail(t, to, subject))
	if code == "" {
		t.Fatalf("no code in %q mail for %s", subject, to)
	}
	return code
}

func uniqueEmail(tag string) string {
	return fmt.Sprintf("e2e-%s-%d@example.test", tag, time.Now().UnixNano())
}

// registerAndVerify returns the verified account's token pair.
func registerAndVerify(t *testing.T, email, password string) map[string]any {
	t.Helper()
	expect(t, call(t, "POST", "/api/auth/v1/register", map[string]any{"email": email, "password": password, "nickname": "Tester"}, nil), 202, "")
	code := mailCode(t, email, "Verification")
	r := call(t, "POST", "/api/auth/v1/register/verify", map[string]any{"email": email, "password": password, "code": code}, nil)
	expect(t, r, 200, "")
	return r.Data
}

func internalHeaders(t *testing.T) map[string]string {
	t.Helper()
	tok, err := os.ReadFile(tokenFile)
	if err != nil {
		t.Fatalf("read internal token: %v", err)
	}
	return map[string]string{"X-Internal-Token": strings.TrimSpace(string(tok))}
}

func TestRegisterVerifyLoginAndProfile(t *testing.T) {
	email, pw := uniqueEmail("reg"), "Passw0rd!"

	expect(t, call(t, "POST", "/api/auth/v1/register", map[string]any{"email": email, "password": "short", "nickname": "Tester"}, nil), 400, "WeakPassword")
	expect(t, call(t, "POST", "/api/auth/v1/register", map[string]any{"email": "not-an-email", "password": pw, "nickname": "Tester"}, nil), 400, "InvalidRequest")

	tokens := registerAndVerify(t, email, pw)
	access := tokens["access_token"].(string)

	// pending -> active, and the token works
	me := call(t, "GET", "/api/auth/v1/me", nil, bearer(access))
	expect(t, me, 200, "")
	if me.Data["status"] != "active" || me.Data["email"] != email {
		t.Fatalf("me: %s", me.raw)
	}

	// registering an existing email looks the same as a new one
	expect(t, call(t, "POST", "/api/auth/v1/register", map[string]any{"email": email, "password": pw, "nickname": "Again"}, nil), 202, "")
	if text := waitMail(t, email, "Account already exists"); codeRe.MatchString(text) {
		t.Fatal("the already-registered notice must not contain a code")
	}
}

func TestLoginFailuresAndLock(t *testing.T) {
	email, pw := uniqueEmail("lock"), "Passw0rd!"
	registerAndVerify(t, email, pw)

	expect(t, call(t, "POST", "/api/auth/v1/login", map[string]any{"email": "nobody-" + email, "password": pw}, nil), 401, "InvalidCredentials")
	for i := 0; i < 5; i++ {
		expect(t, call(t, "POST", "/api/auth/v1/login", map[string]any{"email": email, "password": "Wrong123"}, nil), 401, "InvalidCredentials")
	}
	// locked now: even the right password gets the same answer as an unknown
	// email, so the lockout does not reveal that the account exists
	expect(t, call(t, "POST", "/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil), 401, "InvalidCredentials")
}

// Re-registering a pending email replaces its password, so verification must
// require the current password: otherwise the mailbox owner would activate an
// account with a password someone else chose.
func TestVerifyRequiresCurrentPassword(t *testing.T) {
	email, ownerPw, otherPw := uniqueEmail("hijack"), "Owner123!", "Attack123!"
	reg := func(pw string) {
		expect(t, call(t, "POST", "/api/auth/v1/register", map[string]any{"email": email, "password": pw, "nickname": "Tester"}, nil), 202, "")
	}
	verify := func(pw, code string) resp {
		return call(t, "POST", "/api/auth/v1/register/verify", map[string]any{"email": email, "password": pw, "code": code}, nil)
	}

	reg(ownerPw)
	code := mailCode(t, email, "Verification")
	reg(otherPw) // someone else re-registers before the owner verifies (no new mail: cooldown)

	// the owner's code plus the owner's password no longer matches the account
	expect(t, verify(ownerPw, code), 400, "InvalidOTP")
	expect(t, verify("", code), 400, "InvalidRequest")
	expect(t, call(t, "POST", "/api/auth/v1/login", map[string]any{"email": email, "password": otherPw}, nil), 403, "EmailNotVerified")

	// the owner registers again; the failed attempt did not use up the code
	reg(ownerPw)
	expect(t, verify(ownerPw, code), 200, "")
	expect(t, call(t, "POST", "/api/auth/v1/login", map[string]any{"email": email, "password": otherPw}, nil), 401, "InvalidCredentials")
	expect(t, call(t, "POST", "/api/auth/v1/login", map[string]any{"email": email, "password": ownerPw}, nil), 200, "")
}

func TestRefreshRotationAndReuseDetection(t *testing.T) {
	email, pw := uniqueEmail("refresh"), "Passw0rd!"
	tokens := registerAndVerify(t, email, pw)
	r1 := tokens["refresh_token"].(string)

	rot := call(t, "POST", "/api/auth/v1/token/refresh", map[string]any{"refresh_token": r1}, nil)
	expect(t, rot, 200, "")
	r2 := rot.Data["refresh_token"].(string)
	if r2 == r1 {
		t.Fatal("refresh token not rotated")
	}
	// replaying the rotated token revokes the whole family, including r2
	expect(t, call(t, "POST", "/api/auth/v1/token/refresh", map[string]any{"refresh_token": r1}, nil), 401, "InvalidToken")
	expect(t, call(t, "POST", "/api/auth/v1/token/refresh", map[string]any{"refresh_token": r2}, nil), 401, "InvalidToken")

	// logout revokes the family of a fresh login
	login := call(t, "POST", "/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil)
	expect(t, login, 200, "")
	r3 := login.Data["tokens"].(map[string]any)["refresh_token"].(string)
	expect(t, call(t, "POST", "/api/auth/v1/logout", map[string]any{"refresh_token": r3}, nil), 204, "")
	expect(t, call(t, "POST", "/api/auth/v1/token/refresh", map[string]any{"refresh_token": r3}, nil), 401, "InvalidToken")
}

func TestTOTPLogin(t *testing.T) {
	email, pw := uniqueEmail("totp"), "Passw0rd!"
	access := registerAndVerify(t, email, pw)["access_token"].(string)

	setup := call(t, "POST", "/api/auth/v1/me/totp/setup", nil, bearer(access))
	expect(t, setup, 200, "")
	secret := setup.Data["secret"].(string)
	if !strings.HasPrefix(setup.Data["otpauth_uri"].(string), "otpauth://totp/") {
		t.Fatalf("uri: %s", setup.raw)
	}
	step := security.TOTPStep(time.Now())
	codeAt := func(s int64) string { c, _ := security.TOTPCode(secret, s); return c }

	expect(t, call(t, "POST", "/api/auth/v1/me/totp/enable", map[string]any{"code": "000000"}, bearer(access)), 400, "InvalidOTP")
	expect(t, call(t, "POST", "/api/auth/v1/me/totp/enable", map[string]any{"code": codeAt(step)}, bearer(access)), 200, "")

	login := call(t, "POST", "/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil)
	expect(t, login, 200, "")
	if login.Data["mfa_required"] != true {
		t.Fatalf("expected mfa_required: %s", login.raw)
	}
	mfaToken := login.Data["mfa_token"].(string)

	// the code already used to enable TOTP is rejected (replay)
	expect(t, call(t, "POST", "/api/auth/v1/login/mfa", map[string]any{"mfa_token": mfaToken, "code": codeAt(step)}, nil), 400, "InvalidOTP")
	done := call(t, "POST", "/api/auth/v1/login/mfa", map[string]any{"mfa_token": mfaToken, "code": codeAt(step + 1)}, nil)
	expect(t, done, 200, "")
	// mfa token is single use
	expect(t, call(t, "POST", "/api/auth/v1/login/mfa", map[string]any{"mfa_token": mfaToken, "code": codeAt(step - 1)}, nil), 401, "InvalidToken")

	access2 := done.Data["access_token"].(string)
	expect(t, call(t, "POST", "/api/auth/v1/me/totp/disable", map[string]any{"code": codeAt(step - 1)}, bearer(access2)), 200, "")
}

// Wrong TOTP codes are limited per user, so a stolen access token cannot
// brute-force /me/totp/disable.
func TestTOTPFailureLimit(t *testing.T) {
	email, pw := uniqueEmail("totpfail"), "Passw0rd!"
	access := registerAndVerify(t, email, pw)["access_token"].(string)

	setup := call(t, "POST", "/api/auth/v1/me/totp/setup", nil, bearer(access))
	expect(t, setup, 200, "")
	secret := setup.Data["secret"].(string)
	step := security.TOTPStep(time.Now())
	codeAt := func(s int64) string { c, _ := security.TOTPCode(secret, s); return c }
	expect(t, call(t, "POST", "/api/auth/v1/me/totp/enable", map[string]any{"code": codeAt(step)}, bearer(access)), 200, "")

	wrong := codeAt(step + 10) // a valid-looking code outside the accepted window
	for i := 0; i < 5; i++ {
		expect(t, call(t, "POST", "/api/auth/v1/me/totp/disable", map[string]any{"code": wrong}, bearer(access)), 400, "InvalidOTP")
	}
	// at the limit even the right code is refused
	expect(t, call(t, "POST", "/api/auth/v1/me/totp/disable", map[string]any{"code": codeAt(step + 1)}, bearer(access)), 429, "TooManyRequests")
}

// The TOTP failure limit must hold for concurrent requests too: only the first
// five attempts may reach the code comparison.
func TestTOTPFailureLimitConcurrent(t *testing.T) {
	email, pw := uniqueEmail("totprace"), "Passw0rd!"
	access := registerAndVerify(t, email, pw)["access_token"].(string)

	setup := call(t, "POST", "/api/auth/v1/me/totp/setup", nil, bearer(access))
	expect(t, setup, 200, "")
	secret := setup.Data["secret"].(string)
	step := security.TOTPStep(time.Now())
	codeAt := func(s int64) string { c, _ := security.TOTPCode(secret, s); return c }
	expect(t, call(t, "POST", "/api/auth/v1/me/totp/enable", map[string]any{"code": codeAt(step)}, bearer(access)), 200, "")

	const n = 30
	results := make(chan resp, n)
	var start sync.WaitGroup
	start.Add(1)
	for i := 0; i < n; i++ {
		go func() {
			start.Wait()
			results <- call(t, "POST", "/api/auth/v1/me/totp/disable", map[string]any{"code": codeAt(step + 10)}, bearer(access))
		}()
	}
	start.Done()
	counts := map[string]int{}
	for i := 0; i < n; i++ {
		counts[(<-results).Error.Code]++
	}
	if counts["InvalidOTP"] != 5 || counts["TooManyRequests"] != n-5 {
		t.Fatalf("want 5 InvalidOTP and %d TooManyRequests, got %v", n-5, counts)
	}
}

func TestChangeAndResetPassword(t *testing.T) {
	email, pw := uniqueEmail("pw"), "Passw0rd!"
	tokens := registerAndVerify(t, email, pw)
	oldAccess := tokens["access_token"].(string)

	expect(t, call(t, "POST", "/api/auth/v1/me/password", map[string]any{"old_password": "Wrong123", "new_password": "N3wPassw0rd"}, bearer(oldAccess)), 400, "InvalidPassword")
	ch := call(t, "POST", "/api/auth/v1/me/password", map[string]any{"old_password": pw, "new_password": "N3wPassw0rd"}, bearer(oldAccess))
	expect(t, ch, 200, "")
	// the old access token is revoked immediately; the new one works
	expect(t, call(t, "GET", "/api/auth/v1/me", nil, bearer(oldAccess)), 401, "InvalidToken")
	expect(t, call(t, "GET", "/api/auth/v1/me", nil, bearer(ch.Data["access_token"].(string))), 200, "")

	// forgot -> reset
	expect(t, call(t, "POST", "/api/auth/v1/password/forgot", map[string]any{"email": email}, nil), 202, "")
	code := mailCode(t, email, "Password reset")
	expect(t, call(t, "POST", "/api/auth/v1/password/reset", map[string]any{"email": email, "code": code, "new_password": "Res3tPassw0rd"}, nil), 204, "")
	expect(t, call(t, "POST", "/api/auth/v1/login", map[string]any{"email": email, "password": "N3wPassw0rd"}, nil), 401, "InvalidCredentials")
	expect(t, call(t, "POST", "/api/auth/v1/login", map[string]any{"email": email, "password": "Res3tPassw0rd"}, nil), 200, "")
	// unknown emails get the same answer
	expect(t, call(t, "POST", "/api/auth/v1/password/forgot", map[string]any{"email": uniqueEmail("ghost")}, nil), 202, "")
}

func TestInternalMemberAPIAndBan(t *testing.T) {
	email, pw := uniqueEmail("ban"), "Passw0rd!"
	tokens := registerAndVerify(t, email, pw)
	access := tokens["access_token"].(string)
	uid := tokens["user"].(map[string]any)["id"].(string)

	// no / wrong internal token
	expect(t, call(t, "GET", "/internal/v1/users", nil, nil), 403, "Forbidden")
	expect(t, call(t, "GET", "/internal/v1/users", nil, map[string]string{"X-Internal-Token": "nope"}), 403, "Forbidden")
	// player tokens do not open internal endpoints
	expect(t, call(t, "GET", "/internal/v1/users", nil, bearer(access)), 403, "Forbidden")

	h := internalHeaders(t)
	list := call(t, "GET", "/internal/v1/users?keyword="+url.QueryEscape(email), nil, h)
	expect(t, list, 200, "")
	if !strings.Contains(string(list.raw), email) {
		t.Fatalf("member not listed: %s", list.raw)
	}
	detail := call(t, "GET", "/internal/v1/users/"+uid, nil, h)
	expect(t, detail, 200, "")
	if logs, _ := detail.Data["recent_logins"].([]any); len(logs) == 0 {
		t.Fatalf("expected login history: %s", detail.raw)
	}

	// ban: existing tokens die at once, login is refused
	expect(t, call(t, "PUT", "/internal/v1/users/"+uid+"/status", map[string]any{"status": "banned"}, h), 200, "")
	expect(t, call(t, "GET", "/api/auth/v1/me", nil, bearer(access)), 401, "InvalidToken")
	expect(t, call(t, "POST", "/api/auth/v1/token/refresh", map[string]any{"refresh_token": tokens["refresh_token"]}, nil), 401, "InvalidToken")
	expect(t, call(t, "POST", "/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil), 403, "AccountBanned")

	// unban
	expect(t, call(t, "PUT", "/internal/v1/users/"+uid+"/status", map[string]any{"status": "active"}, h), 200, "")
	expect(t, call(t, "POST", "/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil), 200, "")
}
