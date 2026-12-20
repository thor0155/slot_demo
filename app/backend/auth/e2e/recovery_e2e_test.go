//go:build e2e

package e2e

import (
	"strings"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/security"
)

// totpPlayer is a verified player with TOTP on and the recovery codes it got.
type totpPlayer struct {
	email, password, access string
	codes                   []string
	codeAt                  func(step int64) string
	step                    int64 // the step whose code turned TOTP on
}

func newTOTPPlayer(t *testing.T, tag string) totpPlayer {
	t.Helper()
	p := totpPlayer{email: e2ekit.UniqueEmail(tag), password: "Passw0rd!"}
	p.access = registerAndVerify(t, p.email, p.password)["access_token"].(string)
	setup := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/setup", nil, e2ekit.Bearer(p.access))
	require.Equal(t, 200, setup.Status, "%s", setup.Raw)
	secret := setup.Map(t)["secret"].(string)
	p.codeAt = func(s int64) string { c, _ := security.TOTPCode(secret, s); return c }
	p.step = security.TOTPStep(time.Now())
	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/enable", map[string]any{"code": p.codeAt(p.step)}, e2ekit.Bearer(p.access))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	var v struct {
		TotpEnabled       bool     `json:"totp_enabled"`
		RecoveryCodes     []string `json:"recovery_codes"`
		RecoveryCodesLeft *int     `json:"recovery_codes_left"`
	}
	resp.Into(t, &v)
	require.True(t, v.TotpEnabled)
	require.Len(t, v.RecoveryCodes, 10)
	require.NotNil(t, v.RecoveryCodesLeft)
	require.Equal(t, 10, *v.RecoveryCodesLeft)
	p.codes = v.RecoveryCodes
	return p
}

func (p totpPlayer) mfaToken(t *testing.T) string {
	t.Helper()
	login := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": p.email, "password": p.password}, nil)
	require.Equal(t, 200, login.Status, "%s", login.Raw)
	require.Equal(t, true, login.Map(t)["mfa_required"], "%s", login.Raw)
	return login.Map(t)["mfa_token"].(string)
}

func codesLeft(t *testing.T, access string) any {
	t.Helper()
	me := e2ekit.Call(t, "GET", e2ekit.AuthURL+"/api/auth/v1/me", nil, e2ekit.Bearer(access))
	require.Equal(t, 200, me.Status, "%s", me.Raw)
	return me.Map(t)["recovery_codes_left"]
}

// A recovery code signs in once, in place of the TOTP code, and the player
// is told by mail.
func TestRecoveryCodeLogin(t *testing.T) {
	p := newTOTPPlayer(t, "recovery")
	code := p.codes[0]

	// typed loosely: upper case, no dashes
	typed := strings.ToUpper(strings.ReplaceAll(code, "-", ""))
	done := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": p.mfaToken(t), "recovery_code": typed}, nil)
	require.Equal(t, 200, done.Status, "%s", done.Raw)
	access := done.Map(t)["access_token"].(string)
	require.EqualValues(t, 9, codesLeft(t, access))
	require.Contains(t, e2ekit.WaitMail(t, p.email, "recovery code"), "9 recovery codes are left")

	// the same code again is refused
	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": p.mfaToken(t), "recovery_code": code}, nil)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidOTP", resp.Error.Code)

	// a code and a recovery code together, or neither, is a bad request
	tok := p.mfaToken(t)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": tok, "code": p.codeAt(p.step + 1), "recovery_code": p.codes[1]}, nil)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.NotEqual(t, "InvalidOTP", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": tok}, nil)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.NotEqual(t, "InvalidOTP", resp.Error.Code)
}

// A new set needs a TOTP code and voids the old one.
func TestRecoveryCodesRegenerate(t *testing.T) {
	p := newTOTPPlayer(t, "recoverynew")

	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/recovery-codes", map[string]any{"code": "000000"}, e2ekit.Bearer(p.access))
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidOTP", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/recovery-codes", map[string]any{"code": p.codeAt(p.step + 1)}, e2ekit.Bearer(p.access))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	var v struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	resp.Into(t, &v)
	require.Len(t, v.RecoveryCodes, 10)
	require.NotContains(t, v.RecoveryCodes, p.codes[0])

	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": p.mfaToken(t), "recovery_code": p.codes[0]}, nil)
	require.Equal(t, 400, resp.Status, "old code still works: %s", resp.Raw)
	require.Equal(t, "InvalidOTP", resp.Error.Code)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": p.mfaToken(t), "recovery_code": v.RecoveryCodes[0]}, nil)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
}

// A recovery code turns TOTP off, and the codes go with it.
func TestRecoveryCodeDisablesTOTP(t *testing.T) {
	p := newTOTPPlayer(t, "recoveryoff")

	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/disable", map[string]any{"recovery_code": p.codes[3]}, e2ekit.Bearer(p.access))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	require.Equal(t, false, resp.Map(t)["totp_enabled"])
	require.Nil(t, codesLeft(t, p.access), "no count while TOTP is off")
	require.Contains(t, e2ekit.WaitMail(t, p.email, "recovery code"), "used to turn off TOTP")

	login := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": p.email, "password": p.password}, nil)
	require.Equal(t, 200, login.Status, "%s", login.Raw)
	require.NotEqual(t, true, login.Map(t)["mfa_required"], "%s", login.Raw)
}

// Wrong recovery codes count toward the TOTP failure limit.
func TestRecoveryCodeFailureLimit(t *testing.T) {
	p := newTOTPPlayer(t, "recoveryfail")

	for i := 0; i < 3; i++ {
		resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/disable", map[string]any{"recovery_code": "0000-0000-0000-0000"}, e2ekit.Bearer(p.access))
		require.Equal(t, 400, resp.Status, "%s", resp.Raw)
		require.Equal(t, "InvalidOTP", resp.Error.Code)
	}
	for i := 0; i < 2; i++ {
		resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/disable", map[string]any{"code": p.codeAt(p.step + 10)}, e2ekit.Bearer(p.access))
		require.Equal(t, 400, resp.Status, "%s", resp.Raw)
		require.Equal(t, "InvalidOTP", resp.Error.Code)
	}
	// at the limit even a right recovery code is refused, and not spent
	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/totp/disable", map[string]any{"recovery_code": p.codes[0]}, e2ekit.Bearer(p.access))
	require.Equal(t, 429, resp.Status, "%s", resp.Raw)
	require.Equal(t, "TooManyRequests", resp.Error.Code)
	require.EqualValues(t, 10, codesLeft(t, p.access))
}

// One recovery code is enough to get back in: the sign-in with it opens a
// window in which a new authenticator replaces the lost one, for that client
// only.
func TestRecoveryReenroll(t *testing.T) {
	p := newTOTPPlayer(t, "reenroll")
	setupURL, enableURL := e2ekit.AuthURL+"/api/auth/v1/me/totp/setup", e2ekit.AuthURL+"/api/auth/v1/me/totp/enable"

	// without a recovery-code sign-in TOTP cannot be set up again
	resp := e2ekit.Call(t, "POST", setupURL, nil, e2ekit.Bearer(p.access))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)

	done := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": p.mfaToken(t), "recovery_code": p.codes[0]}, nil)
	require.Equal(t, 200, done.Status, "%s", done.Raw)
	var pair struct {
		AccessToken string `json:"access_token"`
		Reenroll    struct {
			Token string    `json:"token"`
			Until time.Time `json:"until"`
		} `json:"reenroll"`
	}
	done.Into(t, &pair)
	access, reenroll := pair.AccessToken, pair.Reenroll.Token
	require.NotEmpty(t, reenroll, "%s", done.Raw)
	require.WithinDuration(t, time.Now().Add(30*time.Minute), pair.Reenroll.Until, time.Minute)

	// the window is that sign-in's: another session of the player, or a
	// wrong token, cannot use it
	resp = e2ekit.Call(t, "POST", setupURL, map[string]any{}, e2ekit.Bearer(p.access))
	require.Equal(t, 409, resp.Status, "older session: %s", resp.Raw)
	resp = e2ekit.Call(t, "POST", setupURL, map[string]any{"reenroll_token": reenroll + "x"}, e2ekit.Bearer(access))
	require.Equal(t, 409, resp.Status, "wrong token: %s", resp.Raw)

	// a new authenticator, confirmed with its own code
	setup := e2ekit.Call(t, "POST", setupURL, map[string]any{"reenroll_token": reenroll}, e2ekit.Bearer(access))
	require.Equal(t, 200, setup.Status, "%s", setup.Raw)
	secret := setup.Map(t)["secret"].(string)
	newAt := func(s int64) string { c, _ := security.TOTPCode(secret, s); return c }
	// a used time step is refused per player, whichever the secret (replay)
	used := map[int64]bool{p.step: true}
	free := func() int64 {
		now := security.TOTPStep(time.Now())
		for _, s := range []int64{now, now + 1, now - 1} {
			if !used[s] {
				used[s] = true
				return s
			}
		}
		t.Fatal("no unused step in the window")
		return 0
	}
	resp = e2ekit.Call(t, "POST", enableURL, map[string]any{"code": "000000"}, e2ekit.Bearer(access))
	require.Equal(t, 409, resp.Status, "no token: %s", resp.Raw)
	resp = e2ekit.Call(t, "POST", enableURL, map[string]any{"code": newAt(free()), "reenroll_token": reenroll}, e2ekit.Bearer(access))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	var v struct {
		TotpEnabled   bool     `json:"totp_enabled"`
		RecoveryCodes []string `json:"recovery_codes"`
	}
	resp.Into(t, &v)
	require.True(t, v.TotpEnabled)
	require.Len(t, v.RecoveryCodes, 10)
	require.Contains(t, e2ekit.WaitMail(t, p.email, "authenticator was replaced"), "new TOTP authenticator")

	// the window is spent: no second replacement
	resp = e2ekit.Call(t, "POST", setupURL, map[string]any{"reenroll_token": reenroll}, e2ekit.Bearer(access))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)

	// the old authenticator and the old codes no longer work; the new ones do
	tok := p.mfaToken(t)
	old := free()
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": tok, "code": p.codeAt(old)}, nil)
	require.Equal(t, 400, resp.Status, "old authenticator: %s", resp.Raw)
	delete(used, old) // refused as wrong, not spent
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": tok, "recovery_code": p.codes[1]}, nil)
	require.Equal(t, 400, resp.Status, "old code: %s", resp.Raw)
	resp = e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/mfa", map[string]any{"mfa_token": tok, "code": newAt(free())}, nil)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	require.Nil(t, resp.Map(t)["reenroll"], "a TOTP sign-in opens no window: %s", resp.Raw)
}
