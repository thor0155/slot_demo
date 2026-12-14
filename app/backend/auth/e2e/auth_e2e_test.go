//go:build e2e

// End-to-end tests against a running stack (task docker:up):
//
//	task auth:e2e
//
// AUTH_URL (default http://localhost:8081), MAILPIT_URL (http://127.0.0.1:8025)
// and SECRETS_DIR (<repo>/.secrets) can be overridden (see slotdemo/pkg/e2ekit).
package e2e

import (
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

	"github.com/thor0155/go-framework/security"
)

// registerAndVerify returns the verified account's token pair.
func registerAndVerify(t *testing.T, email, password string) map[string]any {
	t.Helper()
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register", map[string]any{"email": email, "password": password, "nickname": "Tester"}, nil), 202, "")
	code := e2ekit.MailCode(t, email, "Verification")
	r := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register/verify", map[string]any{"email": email, "password": password, "code": code}, nil)
	e2ekit.Expect(t, r, 200, "")
	return r.Map(t)
}

func TestRegisterVerifyLoginAndProfile(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("reg"), "Passw0rd!"

	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register", map[string]any{"email": email, "password": "short", "nickname": "Tester"}, nil), 400, "WeakPassword")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register", map[string]any{"email": "not-an-email", "password": pw, "nickname": "Tester"}, nil), 400, "InvalidRequest")

	tokens := registerAndVerify(t, email, pw)
	access := tokens["access_token"].(string)

	// pending -> active, and the token works
	me := e2ekit.Call(t, "GET", e2ekit.AuthURL+"/api/auth/v1/me", nil, e2ekit.Bearer(access))
	e2ekit.Expect(t, me, 200, "")
	if me.Map(t)["status"] != "active" || me.Map(t)["email"] != email {
		t.Fatalf("me: %s", me.Raw)
	}

	// registering an existing email looks the same as a new one
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register", map[string]any{"email": email, "password": pw, "nickname": "Again"}, nil), 202, "")
	if text := e2ekit.WaitMail(t, email, "Account already exists"); e2ekit.CodeRe.MatchString(text) {
		t.Fatal("the already-registered notice must not contain a code")
	}
}

func TestLoginFailuresAndLock(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("lock"), "Passw0rd!"
	registerAndVerify(t, email, pw)

	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": "nobody-" + email, "password": pw}, nil), 401, "InvalidCredentials")
	for i := 0; i < 5; i++ {
		e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": "Wrong123"}, nil), 401, "InvalidCredentials")
	}
	// locked now: even the right password gets the same answer as an unknown
	// email, so the lockout does not reveal that the account exists
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil), 401, "InvalidCredentials")
}

// Re-registering a pending email replaces its password, so verification must
// require the current password: otherwise the mailbox owner would activate an
// account with a password someone else chose.
func TestVerifyRequiresCurrentPassword(t *testing.T) {
	email, ownerPw, otherPw := e2ekit.UniqueEmail("hijack"), "Owner123!", "Attack123!"
	reg := func(pw string) {
		e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register", map[string]any{"email": email, "password": pw, "nickname": "Tester"}, nil), 202, "")
	}
	verify := func(pw, code string) e2ekit.Resp {
		return e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register/verify", map[string]any{"email": email, "password": pw, "code": code}, nil)
	}

	reg(ownerPw)
	code := e2ekit.MailCode(t, email, "Verification")
	reg(otherPw) // someone else re-registers before the owner verifies (no new mail: cooldown)

	// the owner's code plus the owner's password no longer matches the account
	e2ekit.Expect(t, verify(ownerPw, code), 400, "InvalidOTP")
	e2ekit.Expect(t, verify("", code), 400, "InvalidRequest")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": otherPw}, nil), 403, "EmailNotVerified")

	// the owner registers again; the failed attempt did not use up the code
	reg(ownerPw)
	e2ekit.Expect(t, verify(ownerPw, code), 200, "")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": otherPw}, nil), 401, "InvalidCredentials")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": ownerPw}, nil), 200, "")
}

func TestRefreshRotationAndReuseDetection(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("refresh"), "Passw0rd!"
	tokens := registerAndVerify(t, email, pw)
	r1 := tokens["refresh_token"].(string)

	rot := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/token/refresh", map[string]any{"refresh_token": r1}, nil)
	e2ekit.Expect(t, rot, 200, "")
	r2 := rot.Map(t)["refresh_token"].(string)
	if r2 == r1 {
		t.Fatal("refresh token not rotated")
	}
	// replaying the rotated token revokes the whole family, including r2
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/token/refresh", map[string]any{"refresh_token": r1}, nil), 401, "InvalidToken")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/token/refresh", map[string]any{"refresh_token": r2}, nil), 401, "InvalidToken")

	// logout revokes the family of a fresh login
	login := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil)
	e2ekit.Expect(t, login, 200, "")
	r3 := login.Map(t)["tokens"].(map[string]any)["refresh_token"].(string)
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/logout", map[string]any{"refresh_token": r3}, nil), 204, "")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/token/refresh", map[string]any{"refresh_token": r3}, nil), 401, "InvalidToken")
}

func TestTOTPLogin(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("totp"), "Passw0rd!"
	access := registerAndVerify(t, email, pw)["access_token"].(string)

	setup := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/setup", nil, e2ekit.Bearer(access))
	e2ekit.Expect(t, setup, 200, "")
	secret := setup.Map(t)["secret"].(string)
	if !strings.HasPrefix(setup.Map(t)["otpauth_uri"].(string), "otpauth://totp/") {
		t.Fatalf("uri: %s", setup.Raw)
	}
	step := security.TOTPStep(time.Now())
	codeAt := func(s int64) string { c, _ := security.TOTPCode(secret, s); return c }

	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/enable", map[string]any{"code": "000000"}, e2ekit.Bearer(access)), 400, "InvalidOTP")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/enable", map[string]any{"code": codeAt(step)}, e2ekit.Bearer(access)), 200, "")

	login := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil)
	e2ekit.Expect(t, login, 200, "")
	if login.Map(t)["mfa_required"] != true {
		t.Fatalf("expected mfa_required: %s", login.Raw)
	}
	mfaToken := login.Map(t)["mfa_token"].(string)

	// the code already used to enable TOTP is rejected (replay)
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": mfaToken, "code": codeAt(step)}, nil), 400, "InvalidOTP")
	done := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": mfaToken, "code": codeAt(step + 1)}, nil)
	e2ekit.Expect(t, done, 200, "")
	// mfa token is single use
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": mfaToken, "code": codeAt(step - 1)}, nil), 401, "InvalidToken")

	access2 := done.Map(t)["access_token"].(string)
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/disable", map[string]any{"code": codeAt(step - 1)}, e2ekit.Bearer(access2)), 200, "")
}

// Wrong TOTP codes are limited per user, so a stolen access token cannot
// brute-force /me/totp/disable.
func TestTOTPFailureLimit(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("totpfail"), "Passw0rd!"
	access := registerAndVerify(t, email, pw)["access_token"].(string)

	setup := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/setup", nil, e2ekit.Bearer(access))
	e2ekit.Expect(t, setup, 200, "")
	secret := setup.Map(t)["secret"].(string)
	step := security.TOTPStep(time.Now())
	codeAt := func(s int64) string { c, _ := security.TOTPCode(secret, s); return c }
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/enable", map[string]any{"code": codeAt(step)}, e2ekit.Bearer(access)), 200, "")

	wrong := codeAt(step + 10) // a valid-looking code outside the accepted window
	for i := 0; i < 5; i++ {
		e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/disable", map[string]any{"code": wrong}, e2ekit.Bearer(access)), 400, "InvalidOTP")
	}
	// at the limit even the right code is refused
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/disable", map[string]any{"code": codeAt(step + 1)}, e2ekit.Bearer(access)), 429, "TooManyRequests")
}

// The TOTP failure limit must hold for concurrent requests too: only the first
// five attempts may reach the code comparison.
func TestTOTPFailureLimitConcurrent(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("totprace"), "Passw0rd!"
	access := registerAndVerify(t, email, pw)["access_token"].(string)

	setup := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/setup", nil, e2ekit.Bearer(access))
	e2ekit.Expect(t, setup, 200, "")
	secret := setup.Map(t)["secret"].(string)
	step := security.TOTPStep(time.Now())
	codeAt := func(s int64) string { c, _ := security.TOTPCode(secret, s); return c }
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/enable", map[string]any{"code": codeAt(step)}, e2ekit.Bearer(access)), 200, "")

	const n = 30
	results := make(chan e2ekit.Resp, n)
	var start sync.WaitGroup
	start.Add(1)
	for i := 0; i < n; i++ {
		go func() {
			start.Wait()
			results <- e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/disable", map[string]any{"code": codeAt(step + 10)}, e2ekit.Bearer(access))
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
	email, pw := e2ekit.UniqueEmail("pw"), "Passw0rd!"
	tokens := registerAndVerify(t, email, pw)
	oldAccess := tokens["access_token"].(string)

	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/password", map[string]any{"old_password": "Wrong123", "new_password": "N3wPassw0rd"}, e2ekit.Bearer(oldAccess)), 400, "InvalidPassword")
	ch := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/password", map[string]any{"old_password": pw, "new_password": "N3wPassw0rd"}, e2ekit.Bearer(oldAccess))
	e2ekit.Expect(t, ch, 200, "")
	// the old access token is revoked immediately; the new one works
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.AuthURL+"/api/auth/v1/me", nil, e2ekit.Bearer(oldAccess)), 401, "InvalidToken")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.AuthURL+"/api/auth/v1/me", nil, e2ekit.Bearer(ch.Map(t)["access_token"].(string))), 200, "")

	// forgot -> reset
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/password/forgot", map[string]any{"email": email}, nil), 202, "")
	code := e2ekit.MailCode(t, email, "Password reset")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/password/reset", map[string]any{"email": email, "code": code, "new_password": "Res3tPassw0rd"}, nil), 204, "")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": "N3wPassw0rd"}, nil), 401, "InvalidCredentials")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": "Res3tPassw0rd"}, nil), 200, "")
	// unknown emails get the same answer
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/password/forgot", map[string]any{"email": e2ekit.UniqueEmail("ghost")}, nil), 202, "")
}

func TestInternalMemberAPIAndBan(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("ban"), "Passw0rd!"
	tokens := registerAndVerify(t, email, pw)
	access := tokens["access_token"].(string)
	uid := tokens["user"].(map[string]any)["id"].(string)

	// no / wrong internal token
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.AuthURL+"/internal/v1/users", nil, nil), 403, "Forbidden")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.AuthURL+"/internal/v1/users", nil, map[string]string{"X-Internal-Token": "nope"}), 403, "Forbidden")
	// player tokens do not open internal endpoints
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.AuthURL+"/internal/v1/users", nil, e2ekit.Bearer(access)), 403, "Forbidden")

	h := e2ekit.Internal(t)
	list := e2ekit.Call(t, "GET", e2ekit.AuthURL+"/internal/v1/users?keyword="+url.QueryEscape(email), nil, h)
	e2ekit.Expect(t, list, 200, "")
	if !strings.Contains(string(list.Raw), email) {
		t.Fatalf("member not listed: %s", list.Raw)
	}
	// by IDs (admin's online players page)
	byIDs := e2ekit.Call(t, "GET", e2ekit.AuthURL+"/internal/v1/users?ids=999999999999,"+uid, nil, h)
	e2ekit.Expect(t, byIDs, 200, "")
	var found []struct{ ID string }
	byIDs.Into(t, &found)
	if len(found) != 1 || found[0].ID != uid {
		t.Fatalf("by ids: %s", byIDs.Raw)
	}
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.AuthURL+"/internal/v1/users?ids=1,x", nil, h), 400, "InvalidRequest")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.AuthURL+"/internal/v1/users?ids=0", nil, h), 400, "InvalidRequest")
	detail := e2ekit.Call(t, "GET", e2ekit.AuthURL+"/internal/v1/users/"+uid, nil, h)
	e2ekit.Expect(t, detail, 200, "")
	if logs, _ := detail.Map(t)["recent_logins"].([]any); len(logs) == 0 {
		t.Fatalf("expected login history: %s", detail.Raw)
	}

	// ban: existing tokens die at once, login is refused
	e2ekit.Expect(t, e2ekit.Call(t, "PUT", e2ekit.AuthURL+"/internal/v1/users/"+uid+"/status", map[string]any{"status": "banned"}, h), 200, "")
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.AuthURL+"/api/auth/v1/me", nil, e2ekit.Bearer(access)), 401, "InvalidToken")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/token/refresh", map[string]any{"refresh_token": tokens["refresh_token"]}, nil), 401, "InvalidToken")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil), 403, "AccountBanned")

	// unban
	e2ekit.Expect(t, e2ekit.Call(t, "PUT", e2ekit.AuthURL+"/internal/v1/users/"+uid+"/status", map[string]any{"status": "active"}, h), 200, "")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil), 200, "")
}
