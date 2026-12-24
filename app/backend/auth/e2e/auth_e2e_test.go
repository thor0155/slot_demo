//go:build e2e

// End-to-end tests against a running stack (task docker:up):
//
//	task auth:e2e
//
// AUTH_URL (default http://localhost:8081), MAILPIT_URL (http://127.0.0.1:8025)
// and SECRETS_DIR (<repo>/.secrets) can be overridden (see slotdemo/pkg/e2ekit).
package e2e

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
	authv1 "slotdemo/pkg/pb/slotdemo/auth/v1"

	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/grpcx"
	"github.com/thor0155/go-framework/security"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
)

// registerAndVerify returns the verified account's token pair.
func registerAndVerify(t *testing.T, email, password string) map[string]any {
	t.Helper()
	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register", map[string]any{"email": email, "password": password, "nickname": "Tester"}, nil)
	require.Equal(t, 202, resp.Status, "%s", resp.Raw)
	code := e2ekit.MailCode(t, email, "Verification")
	r := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register/verify", map[string]any{"email": email, "password": password, "code": code}, nil)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	return r.Map(t)
}

func TestRegisterVerifyLoginAndProfile(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("reg"), "Passw0rd!"

	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register", map[string]any{"email": email, "password": "short", "nickname": "Tester"}, nil)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "WeakPassword", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register", map[string]any{"email": "not-an-email", "password": pw, "nickname": "Tester"}, nil)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)

	tokens := registerAndVerify(t, email, pw)
	access := tokens["access_token"].(string)

	// pending -> active, and the token works
	me := e2ekit.Call(t, "GET", e2ekit.AuthURL+"/api/auth/v1/me", nil, e2ekit.Bearer(access))
	require.Equal(t, 200, me.Status, "%s", me.Raw)
	require.Equal(t, "active", me.Map(t)["status"], "me: %s", me.Raw)
	require.EqualValues(t, email, me.Map(t)["email"], "me: %s", me.Raw)

	// an email that has an account is refused at once, and the account is untouched
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register", map[string]any{"email": email, "password": "Other0pw!", "nickname": "Again"}, nil)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "EmailTaken", resp.Error.Code, "%s", resp.Raw)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil)
	require.Equal(t, 200, resp.Status, "the old password still signs in: %s", resp.Raw)
}

func TestLoginFailuresAndLock(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("lock"), "Passw0rd!"
	registerAndVerify(t, email, pw)

	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": "nobody-" + email, "password": pw}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidCredentials", resp.Error.Code)
	for i := 0; i < 5; i++ {
		resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": "Wrong123"}, nil)
		require.Equal(t, 401, resp.Status, "%s", resp.Raw)
		require.Equal(t, "InvalidCredentials", resp.Error.Code)
	}
	// locked now: even the right password gets the same answer as an unknown
	// email, so the lockout does not reveal that the account exists
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidCredentials", resp.Error.Code)
}

// Re-registering a pending email replaces its password, so verification must
// require the current password: otherwise the mailbox owner would activate an
// account with a password someone else chose.
func TestVerifyRequiresCurrentPassword(t *testing.T) {
	email, ownerPw, otherPw := e2ekit.UniqueEmail("hijack"), "Owner123!", "Attack123!"
	reg := func(pw string) {
		resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register", map[string]any{"email": email, "password": pw, "nickname": "Tester"}, nil)
		require.Equal(t, 202, resp.Status, "%s", resp.Raw)
	}
	verify := func(pw, code string) e2ekit.Resp {
		return e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register/verify", map[string]any{"email": email, "password": pw, "code": code}, nil)
	}

	reg(ownerPw)
	code := e2ekit.MailCode(t, email, "Verification")
	reg(otherPw) // someone else re-registers before the owner verifies (no new mail: cooldown)

	// the owner's code plus the owner's password no longer matches the account
	resp := verify(ownerPw, code)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidOTP", resp.Error.Code)
	resp = verify("", code)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": otherPw}, nil)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "EmailNotVerified", resp.Error.Code)

	// the owner registers again; the failed attempt did not use up the code
	reg(ownerPw)
	resp = verify(ownerPw, code)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": otherPw}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidCredentials", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": ownerPw}, nil)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
}

func TestRefreshRotationAndReuseDetection(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("refresh"), "Passw0rd!"
	tokens := registerAndVerify(t, email, pw)
	r1 := tokens["refresh_token"].(string)

	rot := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/token/refresh", map[string]any{"refresh_token": r1}, nil)
	require.Equal(t, 200, rot.Status, "%s", rot.Raw)
	r2 := rot.Map(t)["refresh_token"].(string)
	require.NotEqual(t, r1, r2, "refresh token not rotated")
	// replaying the rotated token revokes the whole family, including r2
	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/token/refresh", map[string]any{"refresh_token": r1}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/token/refresh", map[string]any{"refresh_token": r2}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)

	// logout revokes the family of a fresh login
	login := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil)
	require.Equal(t, 200, login.Status, "%s", login.Raw)
	r3 := login.Map(t)["tokens"].(map[string]any)["refresh_token"].(string)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/logout", map[string]any{"refresh_token": r3}, nil)
	require.Equal(t, 204, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/token/refresh", map[string]any{"refresh_token": r3}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
}

func TestTOTPLogin(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("totp"), "Passw0rd!"
	access := registerAndVerify(t, email, pw)["access_token"].(string)

	setup := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/setup", nil, e2ekit.Bearer(access))
	require.Equal(t, 200, setup.Status, "%s", setup.Raw)
	secret := setup.Map(t)["secret"].(string)
	require.True(t, strings.HasPrefix(setup.Map(t)["otpauth_uri"].(string), "otpauth://totp/"), "uri: %s", setup.Raw)
	step := security.TOTPStep(time.Now())
	codeAt := func(s int64) string { c, _ := security.TOTPCode(secret, s); return c }

	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/enable", map[string]any{"code": "000000"}, e2ekit.Bearer(access))
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidOTP", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/enable", map[string]any{"code": codeAt(step)}, e2ekit.Bearer(access))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)

	login := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil)
	require.Equal(t, 200, login.Status, "%s", login.Raw)
	require.Equal(t, true, login.Map(t)["mfa_required"], "expected mfa_required: %s", login.Raw)
	mfaToken := login.Map(t)["mfa_token"].(string)

	// the code already used to enable TOTP is rejected (replay)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": mfaToken, "code": codeAt(step)}, nil)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidOTP", resp.Error.Code)
	done := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": mfaToken, "code": codeAt(step + 1)}, nil)
	require.Equal(t, 200, done.Status, "%s", done.Raw)
	// mfa token is single use
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": mfaToken, "code": codeAt(step - 1)}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)

	access2 := done.Map(t)["access_token"].(string)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/disable", map[string]any{"code": codeAt(step - 1)}, e2ekit.Bearer(access2))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
}

// Wrong TOTP codes are limited per user, so a stolen access token cannot
// brute-force /me/totp/disable.
func TestTOTPFailureLimit(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("totpfail"), "Passw0rd!"
	access := registerAndVerify(t, email, pw)["access_token"].(string)

	setup := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/setup", nil, e2ekit.Bearer(access))
	require.Equal(t, 200, setup.Status, "%s", setup.Raw)
	secret := setup.Map(t)["secret"].(string)
	step := security.TOTPStep(time.Now())
	codeAt := func(s int64) string { c, _ := security.TOTPCode(secret, s); return c }
	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/enable", map[string]any{"code": codeAt(step)}, e2ekit.Bearer(access))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)

	wrong := codeAt(step + 10) // a valid-looking code outside the accepted window
	for i := 0; i < 5; i++ {
		resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/disable", map[string]any{"code": wrong}, e2ekit.Bearer(access))
		require.Equal(t, 400, resp.Status, "%s", resp.Raw)
		require.Equal(t, "InvalidOTP", resp.Error.Code)
	}
	// at the limit even the right code is refused
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/disable", map[string]any{"code": codeAt(step + 1)}, e2ekit.Bearer(access))
	require.Equal(t, 429, resp.Status, "%s", resp.Raw)
	require.Equal(t, "TooManyRequests", resp.Error.Code)
}

// The TOTP failure limit must hold for concurrent requests too: only the first
// five attempts may reach the code comparison.
func TestTOTPFailureLimitConcurrent(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("totprace"), "Passw0rd!"
	access := registerAndVerify(t, email, pw)["access_token"].(string)

	setup := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/setup", nil, e2ekit.Bearer(access))
	require.Equal(t, 200, setup.Status, "%s", setup.Raw)
	secret := setup.Map(t)["secret"].(string)
	step := security.TOTPStep(time.Now())
	codeAt := func(s int64) string { c, _ := security.TOTPCode(secret, s); return c }
	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/enable", map[string]any{"code": codeAt(step)}, e2ekit.Bearer(access))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)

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
	require.EqualValues(t, 5, counts["InvalidOTP"], "want 5 InvalidOTP and")
	require.EqualValues(t, n-5, counts["TooManyRequests"], "want 5 InvalidOTP and")
}

func TestChangeAndResetPassword(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("pw"), "Passw0rd!"
	tokens := registerAndVerify(t, email, pw)
	oldAccess := tokens["access_token"].(string)

	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/password", map[string]any{"old_password": "Wrong123", "new_password": "N3wPassw0rd"}, e2ekit.Bearer(oldAccess))
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidPassword", resp.Error.Code)
	ch := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/password", map[string]any{"old_password": pw, "new_password": "N3wPassw0rd"}, e2ekit.Bearer(oldAccess))
	require.Equal(t, 200, ch.Status, "%s", ch.Raw)
	// the old access token is revoked immediately; the new one works
	resp = e2ekit.Call(t, "GET", e2ekit.AuthURL+"/api/auth/v1/me", nil, e2ekit.Bearer(oldAccess))
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
	resp = e2ekit.Call(t, "GET", e2ekit.AuthURL+"/api/auth/v1/me", nil, e2ekit.Bearer(ch.Map(t)["access_token"].(string)))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)

	// forgot -> reset
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/password/forgot", map[string]any{"email": email}, nil)
	require.Equal(t, 202, resp.Status, "%s", resp.Raw)
	code := e2ekit.MailCode(t, email, "Password reset")
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/password/reset", map[string]any{"email": email, "code": code, "new_password": "Res3tPassw0rd"}, nil)
	require.Equal(t, 204, resp.Status, "%s", resp.Raw)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": "N3wPassw0rd"}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidCredentials", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": "Res3tPassw0rd"}, nil)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	// unknown emails get the same answer
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/password/forgot", map[string]any{"email": e2ekit.UniqueEmail("ghost")}, nil)
	require.Equal(t, 202, resp.Status, "%s", resp.Raw)
}

func TestInternalMemberAPIAndBan(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("ban"), "Passw0rd!"
	tokens := registerAndVerify(t, email, pw)
	access := tokens["access_token"].(string)
	uid := tokens["user"].(map[string]any)["id"].(string)
	id, err := strconv.ParseUint(uid, 10, 64)
	require.NoError(t, err)
	ctx := context.Background()

	// the internal API is gRPC only: no HTTP route
	resp := e2ekit.Call(t, "GET", e2ekit.AuthURL+"/internal/v1/users", nil, e2ekit.Internal(t))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)

	// no / wrong internal token; player tokens do not open it either
	for name, opt := range map[string]grpc.DialOption{
		"no token":     grpc.EmptyDialOption{},
		"wrong token":  grpcx.WithInternalToken("nope"),
		"player token": grpcx.WithInternalToken(access),
	} {
		_, err := authv1.NewUserServiceClient(e2ekit.Dial(t, e2ekit.AuthGrpcAddr, opt)).ListUsers(ctx, &authv1.ListUsersRequest{})
		r, ok := grpcx.AsRefused(err)
		require.True(t, ok, "%s: %v", name, err)
		require.Equal(t, codes.PermissionDenied, r.Status, name)
	}

	users := e2ekit.AuthUsers(t)
	list, err := users.ListUsers(ctx, &authv1.ListUsersRequest{Keyword: email})
	require.NoError(t, err)
	require.Len(t, list.GetUsers(), 1, "member not listed")
	require.Equal(t, email, list.GetUsers()[0].GetEmail())
	// by IDs (admin's online players page)
	byIDs, err := users.ListUsers(ctx, &authv1.ListUsersRequest{Ids: []uint64{999999999999, id}})
	require.NoError(t, err)
	require.Len(t, byIDs.GetUsers(), 1)
	require.Equal(t, id, byIDs.GetUsers()[0].GetId())
	_, err = users.ListUsers(ctx, &authv1.ListUsersRequest{Ids: []uint64{0}})
	r, ok := grpcx.AsRefused(err)
	require.True(t, ok, "%v", err)
	require.Equal(t, codes.InvalidArgument, r.Status)
	require.Equal(t, "InvalidRequest", r.ErrorCode)
	detail, err := users.GetUser(ctx, &authv1.GetUserRequest{Id: id})
	require.NoError(t, err)
	require.NotEmpty(t, detail.GetUser().GetRecentLogins(), "expected login history")

	// ban: existing tokens die at once, login is refused
	banned := e2ekit.SetUserStatus(t, uid, authv1.UserStatus_USER_STATUS_BANNED)
	require.Equal(t, authv1.UserStatus_USER_STATUS_BANNED, banned.GetStatus())
	resp = e2ekit.Call(t, "GET", e2ekit.AuthURL+"/api/auth/v1/me", nil, e2ekit.Bearer(access))
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/token/refresh", map[string]any{"refresh_token": tokens["refresh_token"]}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidToken", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "AccountBanned", resp.Error.Code)

	// unban
	e2ekit.SetUserStatus(t, uid, authv1.UserStatus_USER_STATUS_ACTIVE)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": email, "password": pw}, nil)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
}

// A player's mails are in the language of their account: the one they
// registered in (the request's, else Accept-Language), then the one they
// chose while signed in.
func TestMailsInTheAccountsLanguage(t *testing.T) {
	email, pw := e2ekit.UniqueEmail("lang"), "Passw0rd!"
	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register",
		map[string]any{"email": email, "password": pw, "nickname": "Tester"}, map[string]string{"Accept-Language": "zh-TW,zh;q=0.9"})
	require.Equal(t, 202, resp.Status, "%s", resp.Raw)
	code := e2ekit.CodeRe.FindString(e2ekit.WaitMail(t, email, "驗證碼"))
	require.NotEmpty(t, code)
	r := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register/verify", map[string]any{"email": email, "password": pw, "code": code}, nil)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	access := r.Map(t)["access_token"].(string)

	me := e2ekit.Call(t, "GET", e2ekit.AuthURL+"/api/auth/v1/me", nil, e2ekit.Bearer(access))
	require.Equal(t, "zh-TW", me.Map(t)["lang"], "me: %s", me.Raw)

	// an unsupported language is refused; a supported one is kept
	for _, body := range []map[string]any{{"lang": "fr"}, {"nickname": "Tester", "lang": ""}} {
		bad := e2ekit.Call(t, "PATCH", e2ekit.AuthURL+"/api/auth/v1/me", body, e2ekit.Bearer(access))
		require.Equal(t, 400, bad.Status, "%v: %s", body, bad.Raw)
	}
	upd := e2ekit.Call(t, "PATCH", e2ekit.AuthURL+"/api/auth/v1/me", map[string]any{"lang": "en"}, e2ekit.Bearer(access))
	require.Equal(t, 200, upd.Status, "%s", upd.Raw)
	require.Equal(t, "en", upd.Map(t)["lang"], "%s", upd.Raw)
	require.Equal(t, "Tester", upd.Map(t)["nickname"], "the nickname stays: %s", upd.Raw)

	// the next mail follows the account, not the request
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/password/forgot", map[string]any{"email": email}, map[string]string{"Accept-Language": "zh-TW"})
	require.Equal(t, 202, resp.Status, "%s", resp.Raw)
	require.Contains(t, e2ekit.WaitMail(t, email, "Password reset"), "Your password reset code")

	// a registration that names its language wins over the header
	other := e2ekit.UniqueEmail("lang2")
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register",
		map[string]any{"email": other, "password": pw, "nickname": "Tester", "lang": "zh-TW"}, map[string]string{"Accept-Language": "en"})
	require.Equal(t, 202, resp.Status, "%s", resp.Raw)
	require.Contains(t, e2ekit.WaitMail(t, other, "驗證碼"), "你的驗證碼")
}
