//go:build e2e

package e2e

import (
	"net/http"
	"slices"
	"testing"

	"slotdemo/pkg/e2ekit"
)

// The first super admin signs in with a password and a TOTP code, and holds
// every permission.
func TestSuperAdminSignsIn(t *testing.T) {
	a := superAdmin(t)
	r := call(t, "GET", "/me", nil, a)
	e2ekit.Expect(t, r, 200, "")
	var me struct {
		Email       string   `json:"email"`
		Role        string   `json:"role"`
		TotpEnabled bool     `json:"totp_enabled"`
		Permissions []string `json:"permissions"`
	}
	r.Into(t, &me)
	if me.Email != bootstrapEmail || me.Role != "super_admin" || !me.TotpEnabled ||
		!slices.Contains(me.Permissions, "admins.manage") || !slices.Contains(me.Permissions, "audit.view") {
		t.Fatalf("me: %s", r.Raw)
	}
	e2ekit.Expect(t, call(t, "GET", "/me", nil, nil), 401, "Unauthorized")
	e2ekit.Expect(t, call(t, "POST", "/auth/login", map[string]any{"email": bootstrapEmail, "password": "wrong-pass1"}, nil),
		401, "InvalidCredentials")
}

// A new admin enrolls TOTP on the first login and cannot sign in without
// it; afterwards every login asks for a code. A viewer cannot manage admins.
func TestFirstLoginEnrollsTOTP(t *testing.T) {
	a := newAdmin(t, "viewer")
	s := login(t, a.Email, a.Password)
	if !s.EnrollRequired || s.EnrollToken == "" || s.Secret == "" || s.MfaToken != "" {
		t.Fatalf("first login: %+v", s)
	}
	r, _ := raw(t, "POST", "/auth/totp/enable", map[string]any{"enroll_token": s.EnrollToken, "code": "000000"}, nil, nil)
	e2ekit.Expect(t, r, 400, "InvalidOTP")
	finish(t, a, s)

	if s = login(t, a.Email, a.Password); !s.MfaRequired || s.EnrollRequired {
		t.Fatalf("second login: %+v", s)
	}
	finish(t, a, s)
	e2ekit.Expect(t, call(t, "GET", "/me", nil, a), 200, "")
	e2ekit.Expect(t, call(t, "GET", "/admins", nil, a), 403, "Forbidden")
	e2ekit.Expect(t, call(t, "GET", "/audit-logs", nil, a), 403, "Forbidden")
	e2ekit.Expect(t, call(t, "POST", "/admins", map[string]any{"email": e2ekit.UniqueEmail("x"), "name": "X X",
		"role": "super_admin", "password": "Passw0rd123"}, a), 403, "Forbidden")
}

// Refresh tokens rotate through the cookie; presenting a rotated one ends
// the whole family. Refresh needs the CSRF header.
func TestRefreshRotation(t *testing.T) {
	a := newAdmin(t, "operator")
	signIn(t, a)
	r, _ := raw(t, "POST", "/auth/refresh", nil, nil, a.Refresh)
	e2ekit.Expect(t, r, 403, "Forbidden")

	r, next := raw(t, "POST", "/auth/refresh", nil, csrf, a.Refresh)
	e2ekit.Expect(t, r, 200, "")
	if next == nil || next.Value == a.Refresh.Value {
		t.Fatalf("no rotated cookie: %+v", next)
	}
	r, _ = raw(t, "POST", "/auth/refresh", nil, csrf, a.Refresh) // reused
	e2ekit.Expect(t, r, 401, "InvalidToken")
	r, _ = raw(t, "POST", "/auth/refresh", nil, csrf, next) // the family is gone
	e2ekit.Expect(t, r, 401, "InvalidToken")

	signIn(t, a)
	r, cleared := raw(t, "POST", "/auth/logout", nil, csrf, a.Refresh)
	if r.Status != http.StatusNoContent || cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("logout: %d %+v", r.Status, cleared)
	}
	r, _ = raw(t, "POST", "/auth/refresh", nil, csrf, a.Refresh)
	e2ekit.Expect(t, r, 401, "InvalidToken")
}

// A new role or status ends the admin's sessions at once; an admin cannot
// change their own; a disabled admin cannot sign in.
func TestRoleAndStatusChanges(t *testing.T) {
	sup := superAdmin(t)
	a := newAdmin(t, "operator")
	signIn(t, a)

	e2ekit.Expect(t, call(t, "PUT", "/admins/"+sup.ID, map[string]any{"role": "viewer"}, sup), 403, "Forbidden")
	e2ekit.Expect(t, call(t, "PUT", "/admins/"+a.ID, map[string]any{"role": "emperor"}, sup), 400, "InvalidRequest")

	r := call(t, "PUT", "/admins/"+a.ID, map[string]any{"role": "viewer", "reason": "e2e demote"}, sup)
	e2ekit.Expect(t, r, 200, "")
	if r.Map(t)["role"] != "viewer" {
		t.Fatalf("update: %s", r.Raw)
	}
	e2ekit.Expect(t, call(t, "GET", "/me", nil, a), 401, "")
	r, _ = raw(t, "POST", "/auth/refresh", nil, csrf, a.Refresh)
	e2ekit.Expect(t, r, 401, "InvalidToken")

	e2ekit.Expect(t, call(t, "PUT", "/admins/"+a.ID, map[string]any{"status": "disabled", "reason": "e2e"}, sup), 200, "")
	e2ekit.Expect(t, call(t, "POST", "/auth/login", map[string]any{"email": a.Email, "password": a.Password}, nil),
		401, "InvalidCredentials")

	// every change is in the audit log, newest first
	r = call(t, "GET", "/audit-logs?target_type=admin&target_id="+a.ID, nil, sup)
	e2ekit.Expect(t, r, 200, "")
	var logs []struct {
		Action     string         `json:"action"`
		AdminEmail string         `json:"admin_email"`
		Reason     string         `json:"reason"`
		Before     map[string]any `json:"before"`
		After      map[string]any `json:"after"`
	}
	r.Into(t, &logs)
	var actions []string
	for _, l := range logs {
		actions = append(actions, l.Action)
	}
	if !slices.Equal(actions, []string{"admin.update", "admin.update", "auth.login", "admin.create"}) {
		t.Fatalf("audit actions: %v", actions)
	}
	if l := logs[1]; l.AdminEmail != bootstrapEmail || l.Reason != "e2e demote" || l.Before["role"] != "operator" || l.After["role"] != "viewer" {
		t.Fatalf("role change entry: %+v", l)
	}
}

// A TOTP reset ends the admin's sessions; the next login enrolls again.
func TestResetTOTP(t *testing.T) {
	sup := superAdmin(t)
	a := newAdmin(t, "viewer")
	signIn(t, a)
	old := a.Secret

	e2ekit.Expect(t, call(t, "POST", "/admins/"+a.ID+"/totp/reset", map[string]any{}, sup), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "POST", "/admins/"+sup.ID+"/totp/reset", map[string]any{"reason": "self"}, sup), 403, "Forbidden")
	r := call(t, "POST", "/admins/"+a.ID+"/totp/reset", map[string]any{"reason": "lost phone"}, sup)
	e2ekit.Expect(t, r, 200, "")
	if r.Map(t)["totp_enabled"] != false {
		t.Fatalf("reset: %s", r.Raw)
	}
	e2ekit.Expect(t, call(t, "GET", "/me", nil, a), 401, "")

	s := login(t, a.Email, a.Password)
	if !s.EnrollRequired || s.Secret == old {
		t.Fatalf("login after a reset: %+v", s)
	}
	finish(t, a, s)
	e2ekit.Expect(t, call(t, "GET", "/me", nil, a), 200, "")
}

// Changing the password checks the current one and ends other sessions;
// this one goes on.
func TestChangePassword(t *testing.T) {
	a := newAdmin(t, "viewer")
	signIn(t, a)
	other := &Admin{Email: a.Email, Password: a.Password, Secret: a.Secret}
	finish(t, other, login(t, a.Email, a.Password)) // a second session

	e2ekit.Expect(t, call(t, "PUT", "/me/password", map[string]any{"current_password": "wrong-pass1", "new_password": "N3wPassword"}, a),
		400, "InvalidPassword")
	e2ekit.Expect(t, call(t, "PUT", "/me/password", map[string]any{"current_password": a.Password, "new_password": "short"}, a),
		400, "WeakPassword")
	r, cookie := raw(t, "PUT", "/me/password", map[string]any{"current_password": a.Password, "new_password": "N3wPassword"}, a.auth(), nil)
	e2ekit.Expect(t, r, 200, "")
	var sess session
	r.Into(t, &sess)
	if cookie == nil || sess.AccessToken == "" {
		t.Fatal("no new session")
	}
	e2ekit.Expect(t, call(t, "GET", "/me", nil, &Admin{Access: sess.AccessToken}), 200, "")
	e2ekit.Expect(t, call(t, "GET", "/me", nil, other), 401, "")
	e2ekit.Expect(t, call(t, "POST", "/auth/login", map[string]any{"email": a.Email, "password": a.Password}, nil),
		401, "InvalidCredentials")
	if s := login(t, a.Email, "N3wPassword"); !s.MfaRequired {
		t.Fatalf("login with the new password: %+v", s)
	}
}

// Wrong passwords lock the account for a while: then even the right one fails.
func TestLockout(t *testing.T) {
	a := newAdmin(t, "viewer")
	for range 5 {
		e2ekit.Expect(t, call(t, "POST", "/auth/login", map[string]any{"email": a.Email, "password": "wrong-pass1"}, nil),
			401, "InvalidCredentials")
	}
	e2ekit.Expect(t, call(t, "POST", "/auth/login", map[string]any{"email": a.Email, "password": a.Password}, nil),
		401, "InvalidCredentials")
}

// Admin creation is validated, and an email is used once.
func TestCreateValidation(t *testing.T) {
	sup := superAdmin(t)
	a := newAdmin(t, "viewer")
	for _, bad := range []map[string]any{
		{"email": "not-an-email", "name": "Bad One", "role": "viewer", "password": "Passw0rd123"},
		{"email": e2ekit.UniqueEmail("x"), "name": "B", "role": "viewer", "password": "Passw0rd123"},
		{"email": e2ekit.UniqueEmail("x"), "name": "Bad One", "role": "king", "password": "Passw0rd123"},
	} {
		e2ekit.Expect(t, call(t, "POST", "/admins", bad, sup), 400, "InvalidRequest")
	}
	e2ekit.Expect(t, call(t, "POST", "/admins", map[string]any{"email": e2ekit.UniqueEmail("x"), "name": "Weak One",
		"role": "viewer", "password": "short"}, sup), 400, "WeakPassword")
	e2ekit.Expect(t, call(t, "POST", "/admins", map[string]any{"email": a.Email, "name": "Again", "role": "viewer",
		"password": "Passw0rd123"}, sup), 409, "Conflict")

	r := call(t, "GET", "/admins?size=100", nil, sup)
	e2ekit.Expect(t, r, 200, "")
	if r.Page.Total < 2 {
		t.Fatalf("admins: %s", r.Raw)
	}
}
