//go:build e2e

package e2e

import (
	"net/http"
	"testing"

	"slotdemo/pkg/e2ekit"

	"github.com/stretchr/testify/require"
)

// The first super admin signs in with a password and a TOTP code, and holds
// every permission.
func TestSuperAdminSignsIn(t *testing.T) {
	a := superAdmin(t)
	r := call(t, "GET", "/me", nil, a)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var me struct {
		Email       string   `json:"email"`
		Role        string   `json:"role"`
		TotpEnabled bool     `json:"totp_enabled"`
		Permissions []string `json:"permissions"`
	}
	r.Into(t, &me)
	require.EqualValues(t, bootstrapEmail, me.Email, "me: %s", r.Raw)
	require.Equal(t, "super_admin", me.Role, "me: %s", r.Raw)
	require.True(t, me.TotpEnabled, "me: %s", r.Raw)
	require.Contains(t, me.Permissions, "admins.manage", "me: %s", r.Raw)
	require.Contains(t, me.Permissions, "audit.view", "me: %s", r.Raw)
	resp := call(t, "GET", "/me", nil, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Unauthorized", resp.Error.Code)
	resp = call(t, "POST", "/auth/login", map[string]any{"email": bootstrapEmail, "password": "wrong-pass1"}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidCredentials", resp.Error.Code)
}

// A new admin enrolls TOTP on the first login and cannot sign in without
// it; afterwards every login asks for a code. A viewer cannot manage admins.
func TestFirstLoginEnrollsTOTP(t *testing.T) {
	a := newAdmin(t, "viewer")
	s := login(t, a.Email, a.Password)
	require.True(t, s.EnrollRequired, "first login: %+v", s)
	require.NotEmpty(t, s.EnrollToken, "first login: %+v", s)
	require.NotEmpty(t, s.Secret, "first login: %+v", s)
	require.Empty(t, s.MfaToken, "first login: %+v", s)
	r, _ := raw(t, "POST", "/auth/totp/enable", map[string]any{"enroll_token": s.EnrollToken, "code": "000000"}, nil, nil)
	require.Equal(t, 400, r.Status, "%s", r.Raw)
	require.Equal(t, "InvalidOTP", r.Error.Code)
	finish(t, a, s)

	s = login(t, a.Email, a.Password)
	require.True(t, s.MfaRequired, "second login: %+v", s)
	require.False(t, s.EnrollRequired, "second login: %+v", s)
	finish(t, a, s)
	resp := call(t, "GET", "/me", nil, a)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = call(t, "GET", "/admins", nil, a)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
	resp = call(t, "GET", "/audit-logs", nil, a)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
	resp = sensitive(t, "POST", "/admins", map[string]any{"email": e2ekit.UniqueEmail("x"), "name": "X X",
		"role": "super_admin", "password": "Passw0rd123"}, a)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
}

// Refresh tokens rotate through the cookie; presenting a rotated one ends
// the whole family. Refresh needs the CSRF header.
func TestRefreshRotation(t *testing.T) {
	a := newAdmin(t, "operator")
	signIn(t, a)
	r, _ := raw(t, "POST", "/auth/refresh", nil, nil, a.Refresh)
	require.Equal(t, 403, r.Status, "%s", r.Raw)
	require.Equal(t, "Forbidden", r.Error.Code)

	r, next := raw(t, "POST", "/auth/refresh", nil, csrf, a.Refresh)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.NotNil(t, next, "no rotated cookie: %+v", next)
	require.NotEqual(t, a.Refresh.Value, next.Value, "no rotated cookie")
	r, _ = raw(t, "POST", "/auth/refresh", nil, csrf, a.Refresh) // reused
	require.Equal(t, 401, r.Status, "%s", r.Raw)
	require.Equal(t, "InvalidToken", r.Error.Code)
	r, _ = raw(t, "POST", "/auth/refresh", nil, csrf, next) // the family is gone
	require.Equal(t, 401, r.Status, "%s", r.Raw)
	require.Equal(t, "InvalidToken", r.Error.Code)

	signIn(t, a)
	r, cleared := raw(t, "POST", "/auth/logout", nil, csrf, a.Refresh)
	require.EqualValues(t, http.StatusNoContent, r.Status, "logout")
	require.NotNil(t, cleared, "logout: %d %+v", r.Status, cleared)
	require.True(t, cleared.MaxAge < 0, "logout: %d %+v", r.Status, cleared)
	r, _ = raw(t, "POST", "/auth/refresh", nil, csrf, a.Refresh)
	require.Equal(t, 401, r.Status, "%s", r.Raw)
	require.Equal(t, "InvalidToken", r.Error.Code)
}

// A new role or status ends the admin's sessions at once; an admin cannot
// change their own; a disabled admin cannot sign in.
func TestRoleAndStatusChanges(t *testing.T) {
	sup := superAdmin(t)
	a := newAdmin(t, "operator")
	signIn(t, a)

	resp := sensitive(t, "PUT", "/admins/"+sup.ID, map[string]any{"role": "viewer"}, sup)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "SelfChange", resp.Error.Code)
	resp = sensitive(t, "PUT", "/admins/"+a.ID, map[string]any{"role": "emperor"}, sup)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)

	r := sensitive(t, "PUT", "/admins/"+a.ID, map[string]any{"role": "viewer", "reason": "e2e demote"}, sup)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.Equal(t, "viewer", r.Map(t)["role"], "update: %s", r.Raw)
	resp = call(t, "GET", "/me", nil, a)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	r, _ = raw(t, "POST", "/auth/refresh", nil, csrf, a.Refresh)
	require.Equal(t, 401, r.Status, "%s", r.Raw)
	require.Equal(t, "InvalidToken", r.Error.Code)

	resp = sensitive(t, "PUT", "/admins/"+a.ID, map[string]any{"status": "disabled", "reason": "e2e"}, sup)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = call(t, "POST", "/auth/login", map[string]any{"email": a.Email, "password": a.Password}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidCredentials", resp.Error.Code)

	// every change is in the audit log, newest first
	r = call(t, "GET", "/audit-logs?target_type=admin&target_id="+a.ID, nil, sup)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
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
	require.Equal(t, []string{"admin.update", "admin.update", "auth.login", "admin.create"}, actions, "audit actions")
	l := logs[1]
	require.EqualValues(t, bootstrapEmail, l.AdminEmail, "role change entry")
	require.Equal(t, "e2e demote", l.Reason, "role change entry")
	require.Equal(t, "operator", l.Before["role"], "role change entry")
	require.Equal(t, "viewer", l.After["role"], "role change entry")
}

// A TOTP reset ends the admin's sessions; the next login enrolls again.
func TestResetTOTP(t *testing.T) {
	sup := superAdmin(t)
	a := newAdmin(t, "viewer")
	signIn(t, a)
	old := a.Secret

	resp := sensitive(t, "POST", "/admins/"+a.ID+"/totp/reset", map[string]any{}, sup)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = sensitive(t, "POST", "/admins/"+sup.ID+"/totp/reset", map[string]any{"reason": "self"}, sup)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "SelfChange", resp.Error.Code)
	r := sensitive(t, "POST", "/admins/"+a.ID+"/totp/reset", map[string]any{"reason": "lost phone"}, sup)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.Equal(t, false, r.Map(t)["totp_enabled"], "reset: %s", r.Raw)
	resp = call(t, "GET", "/me", nil, a)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)

	s := login(t, a.Email, a.Password)
	require.True(t, s.EnrollRequired, "login after a reset: %+v", s)
	require.NotEqual(t, old, s.Secret, "login after a reset")
	finish(t, a, s)
	resp = call(t, "GET", "/me", nil, a)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
}

// Changing the password checks the current one and ends other sessions;
// this one goes on.
func TestChangePassword(t *testing.T) {
	a := newAdmin(t, "viewer")
	signIn(t, a)
	other := &Admin{Email: a.Email, Password: a.Password, Secret: a.Secret}
	finish(t, other, login(t, a.Email, a.Password)) // a second session

	resp := call(t, "PUT", "/me/password", map[string]any{"current_password": "wrong-pass1", "new_password": "N3wPassword"}, a)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidPassword", resp.Error.Code)
	resp = call(t, "PUT", "/me/password", map[string]any{"current_password": a.Password, "new_password": "short"}, a)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "WeakPassword", resp.Error.Code)
	r, cookie := raw(t, "PUT", "/me/password", map[string]any{"current_password": a.Password, "new_password": "N3wPassword"}, a.auth(), nil)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var sess session
	r.Into(t, &sess)
	require.NotNil(t, cookie, "no new session")
	require.NotEmpty(t, sess.AccessToken, "no new session")
	resp = call(t, "GET", "/me", nil, &Admin{Access: sess.AccessToken})
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = call(t, "GET", "/me", nil, other)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	resp = call(t, "POST", "/auth/login", map[string]any{"email": a.Email, "password": a.Password}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidCredentials", resp.Error.Code)
	s := login(t, a.Email, "N3wPassword")
	require.True(t, s.MfaRequired, "login with the new password: %+v", s)
}

// Wrong passwords lock the account for a while: then even the right one fails.
func TestLockout(t *testing.T) {
	a := newAdmin(t, "viewer")
	for range 5 {
		resp := call(t, "POST", "/auth/login", map[string]any{"email": a.Email, "password": "wrong-pass1"}, nil)
		require.Equal(t, 401, resp.Status, "%s", resp.Raw)
		require.Equal(t, "InvalidCredentials", resp.Error.Code)
	}
	resp := call(t, "POST", "/auth/login", map[string]any{"email": a.Email, "password": a.Password}, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidCredentials", resp.Error.Code)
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
		resp := sensitive(t, "POST", "/admins", bad, sup)
		require.Equal(t, 400, resp.Status, "%s", resp.Raw)
		require.Equal(t, "InvalidRequest", resp.Error.Code)
	}
	resp := sensitive(t, "POST", "/admins", map[string]any{"email": e2ekit.UniqueEmail("x"), "name": "Weak One",
		"role": "viewer", "password": "short"}, sup)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "WeakPassword", resp.Error.Code)
	resp = sensitive(t, "POST", "/admins", map[string]any{"email": a.Email, "name": "Again", "role": "viewer",
		"password": "Passw0rd123"}, sup)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "EmailTaken", resp.Error.Code)

	r := call(t, "GET", "/admins?size=100", nil, sup)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.True(t, r.Page.Total >= 2, "admins: %s", r.Raw)
}
