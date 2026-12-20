//go:build e2e

// End-to-end tests of the admin service against a running stack
// (task docker:up):
//
//	task admin:e2e
//
// ADMIN_URL (http://localhost:8084), ADMIN_BOOTSTRAP_EMAIL and
// ADMIN_BOOTSTRAP_PASSWORD (the compose defaults) and SECRETS_DIR
// (<repo>/.secrets, for the first super admin's TOTP secret) can be
// overridden.
package e2e

import (
	"bytes"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/security"
)

var (
	adminURL       = e2ekit.Env("ADMIN_URL", "http://localhost:8084") + "/api/admin/v1"
	bootstrapEmail = e2ekit.Env("ADMIN_BOOTSTRAP_EMAIL", "admin@slotdemo.local")
	bootstrapPass  = e2ekit.Env("ADMIN_BOOTSTRAP_PASSWORD", "admin_dev_pw1")
)

// Admin is a signed-in admin: the access token and the refresh cookie.
type Admin struct {
	ID       string
	Email    string
	Password string
	Secret   string // TOTP
	Access   string
	Refresh  *http.Cookie
	// StepUp is the grant of a fresh TOTP code (X-Step-Up), until StepUpUntil.
	StepUp      string
	StepUpUntil time.Time
}

func (a *Admin) auth() map[string]string {
	h := e2ekit.Bearer(a.Access)
	if a.StepUp != "" {
		h["X-Step-Up"] = a.StepUp
	}
	return h
}

// elevate gives a a grant of the sensitive actions with a fresh code,
// unless its grant lasts a while yet.
func elevate(t *testing.T, a *Admin) {
	t.Helper()
	if a.StepUp != "" && time.Until(a.StepUpUntil) > 30*time.Second {
		return
	}
	r := call(t, "POST", "/me/step-up", map[string]any{"code": code(t, a.Email, a.Secret)}, a)
	require.Equal(t, 200, r.Status, "step-up: %s", r.Raw)
	var g struct {
		Token string    `json:"step_up_token"`
		Until time.Time `json:"until"`
	}
	r.Into(t, &g)
	a.StepUp, a.StepUpUntil = g.Token, g.Until
}

// sensitive calls a route that needs a fresh TOTP code (step-up), with a grant.
func sensitive(t *testing.T, method, path string, body any, a *Admin) e2ekit.Resp {
	t.Helper()
	elevate(t, a)
	return call(t, method, path, body, a)
}

// ------------------------------------------------------------------ TOTP

// A TOTP code is accepted once per admin and time step, within a step of
// now. used remembers the last step each admin was given, so a test signs
// in again with the next step's code instead of waiting.
var (
	usedMu sync.Mutex
	used   = map[string]int64{}
)

// code returns a fresh code of secret for the admin email, waiting only
// when the steps around now are used up.
func code(t *testing.T, email, secret string) string {
	t.Helper()
	usedMu.Lock()
	defer usedMu.Unlock()
	now := security.TOTPStep(time.Now())
	step := max(now, used[email]+1)
	if step > now+1 {
		time.Sleep(time.Until(time.Unix((step-1)*security.TOTPPeriod, 0)))
	}
	used[email] = step
	c, err := security.TOTPCode(secret, step)
	require.NoError(t, err)
	return c
}

// ------------------------------------------------------------------ HTTP

// raw posts JSON with headers and returns the decoded answer and the
// refresh cookie it set, if any (the stack serves plain HTTP, so cookies
// are carried by hand rather than by a jar).
func raw(t *testing.T, method, path string, body any, headers map[string]string, cookie *http.Cookie) (e2ekit.Resp, *http.Cookie) {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, adminURL+path, rd)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if cookie != nil {
		req.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
	}
	res, err := e2ekit.HTTP.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(res.Body)
	r := e2ekit.Resp{Status: res.StatusCode, Raw: buf.Bytes()}
	var env struct {
		Data  json.RawMessage `json:"data"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if len(r.Raw) > 0 && json.Unmarshal(r.Raw, &env) == nil {
		r.Data = env.Data
		if env.Error != nil {
			r.Error.Code, r.Error.Message = env.Error.Code, env.Error.Message
		}
	}
	var set *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == "admin_refresh" {
			set = c
		}
	}
	return r, set
}

func call(t *testing.T, method, path string, body any, a *Admin) e2ekit.Resp {
	t.Helper()
	var h map[string]string
	if a != nil {
		h = a.auth()
	}
	return e2ekit.Call(t, method, adminURL+path, body, h)
}

var csrf = map[string]string{"X-Requested-With": "XMLHttpRequest"}

type step struct {
	MfaRequired    bool   `json:"mfa_required"`
	MfaToken       string `json:"mfa_token"`
	EnrollRequired bool   `json:"enroll_required"`
	EnrollToken    string `json:"enroll_token"`
	Secret         string `json:"secret"`
	OtpauthURI     string `json:"otpauth_uri"`
}

func login(t *testing.T, email, password string) step {
	t.Helper()
	r := call(t, "POST", "/auth/login", map[string]any{"email": email, "password": password}, nil)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var s step
	r.Into(t, &s)
	return s
}

type session struct {
	AccessToken string `json:"access_token"`
	Admin       struct {
		ID          string   `json:"id"`
		Role        string   `json:"role"`
		Permissions []string `json:"permissions"`
	} `json:"admin"`
}

// finish completes a login step with a fresh code: MFA, or enrollment.
func finish(t *testing.T, a *Admin, s step) {
	t.Helper()
	path, body := "/auth/login/mfa", map[string]any{"mfa_token": s.MfaToken}
	if s.EnrollRequired {
		a.Secret = s.Secret
		path, body = "/auth/totp/enable", map[string]any{"enroll_token": s.EnrollToken}
	}
	body["code"] = code(t, a.Email, a.Secret)
	r, cookie := raw(t, "POST", path, body, nil, nil)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var sess session
	r.Into(t, &sess)
	require.NotNil(t, cookie, "refresh cookie: %+v", cookie)
	require.True(t, cookie.HttpOnly, "refresh cookie: %+v", cookie)
	require.EqualValues(t, http.SameSiteStrictMode, cookie.SameSite, "refresh cookie")
	require.Equal(t, "/api/admin/v1/auth", cookie.Path, "refresh cookie")
	require.NotContains(t, string(r.Raw), cookie.Value, "the refresh token is in the body too")
	a.ID, a.Access, a.Refresh = sess.Admin.ID, sess.AccessToken, cookie
	a.StepUp = "" // a new session: the grant of the last one has ended
}

// signIn signs a in: password, then TOTP (enrolling on a first login).
func signIn(t *testing.T, a *Admin) {
	t.Helper()
	finish(t, a, login(t, a.Email, a.Password))
}

var (
	superOnce sync.Once
	super     *Admin
)

// superAdmin is the first super admin, signed in once for every test.
func superAdmin(t *testing.T) *Admin {
	t.Helper()
	superOnce.Do(func() {
		a := &Admin{Email: bootstrapEmail, Password: bootstrapPass, Secret: e2ekit.Secret(t, "admin-bootstrap.totp")}
		s := login(t, a.Email, a.Password)
		require.True(t, s.MfaRequired, "the first super admin should be enrolled: %+v", s)
		// another run may have used this step's code: try the next steps
		for i := 0; ; i++ {
			r, cookie := raw(t, "POST", "/auth/login/mfa", map[string]any{"mfa_token": s.MfaToken,
				"code": code(t, a.Email, a.Secret)}, nil, nil)
			if r.Status == 200 {
				var sess session
				r.Into(t, &sess)
				a.ID, a.Access, a.Refresh = sess.Admin.ID, sess.AccessToken, cookie
				break
			}
			require.Equal(t, "InvalidOTP", r.Error.Code, "super admin mfa: %s", r.Raw)
			require.NotEqual(t, 3, i, "super admin mfa: %s", r.Raw)
		}
		super = a
	})
	require.NotNil(t, super, "no super admin")
	return super
}

// newAdmin creates an admin with role (by the super admin), not signed in.
func newAdmin(t *testing.T, role string) *Admin {
	t.Helper()
	a := &Admin{Email: e2ekit.UniqueEmail("admin"), Password: "Passw0rd" + itoa(time.Now().UnixNano()%1e6)}
	r := sensitive(t, "POST", "/admins", map[string]any{"email": a.Email, "name": "E2E " + role, "role": role,
		"password": a.Password, "reason": "e2e"}, superAdmin(t))
	require.Equal(t, 201, r.Status, "%s", r.Raw)
	a.ID = r.Map(t)["id"].(string)
	return a
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
