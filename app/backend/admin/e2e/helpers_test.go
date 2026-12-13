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
	"strings"
	"sync"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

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
}

func (a *Admin) auth() map[string]string { return e2ekit.Bearer(a.Access) }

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
	if err != nil {
		t.Fatal(err)
	}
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
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if cookie != nil {
		req.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
	}
	res, err := e2ekit.HTTP.Do(req)
	if err != nil {
		t.Fatal(err)
	}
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
	e2ekit.Expect(t, r, 200, "")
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
	e2ekit.Expect(t, r, 200, "")
	var sess session
	r.Into(t, &sess)
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/api/admin/v1/auth" {
		t.Fatalf("refresh cookie: %+v", cookie)
	}
	if strings.Contains(string(r.Raw), cookie.Value) {
		t.Fatal("the refresh token is in the body too")
	}
	a.ID, a.Access, a.Refresh = sess.Admin.ID, sess.AccessToken, cookie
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
		if !s.MfaRequired {
			t.Fatalf("the first super admin should be enrolled: %+v", s)
		}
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
			if r.Error.Code != "InvalidOTP" || i == 3 {
				t.Fatalf("super admin mfa: %d %s", r.Status, r.Raw)
			}
		}
		super = a
	})
	if super == nil {
		t.Fatal("no super admin")
	}
	return super
}

// newAdmin creates an admin with role (by the super admin), not signed in.
func newAdmin(t *testing.T, role string) *Admin {
	t.Helper()
	a := &Admin{Email: e2ekit.UniqueEmail("admin"), Password: "Passw0rd" + itoa(time.Now().UnixNano()%1e6)}
	r := call(t, "POST", "/admins", map[string]any{"email": a.Email, "name": "E2E " + role, "role": role,
		"password": a.Password, "reason": "e2e"}, superAdmin(t))
	e2ekit.Expect(t, r, 201, "")
	a.ID = r.Map(t)["id"].(string)
	return a
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
