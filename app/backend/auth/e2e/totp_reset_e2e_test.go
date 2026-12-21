//go:build e2e

package e2e

import (
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

	"github.com/stretchr/testify/require"
)

// A player with no authenticator and no recovery code asks on the sign-in
// page to turn TOTP off; it waits 72 hours, and any signed-in session, or a
// password change, cancels it. (That it takes effect after the wait is
// covered by the totpreset unit tests.)
func TestTOTPResetRequest(t *testing.T) {
	p := newTOTPPlayer(t, "selfreset")
	reset := func(token string) e2ekit.Resp {
		return e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login/totp-reset", map[string]any{"mfa_token": token}, nil)
	}
	me := func(access string) map[string]any {
		resp := e2ekit.Call(t, "GET", e2ekit.AuthURL+"/api/auth/v1/me", nil, e2ekit.Bearer(access))
		require.Equal(t, 200, resp.Status, "%s", resp.Raw)
		return resp.Map(t)
	}

	// the password first: no mfa_token, no request
	resp := reset("not-a-token")
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)

	token := p.mfaToken(t)
	resp = reset(token)
	require.Equal(t, 202, resp.Status, "%s", resp.Raw)
	due, err := time.Parse(time.RFC3339, resp.Map(t)["due_at"].(string))
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().Add(72*time.Hour), due, time.Minute)
	require.Contains(t, e2ekit.WaitMail(t, p.email, "Request to turn off two-step verification"), "cancel the request")

	// asking again answers the same request
	resp = reset(token)
	require.Equal(t, 202, resp.Status, "%s", resp.Raw)
	require.Equal(t, due.Format(time.RFC3339), mustTime(t, resp.Map(t)["due_at"]).Format(time.RFC3339))

	// the next sign-in still needs the second step, and tells when
	login := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": p.email, "password": p.password}, nil)
	require.Equal(t, 200, login.Status, "%s", login.Raw)
	require.Equal(t, true, login.Map(t)["mfa_required"])
	require.NotEmpty(t, login.Map(t)["totp_reset_due_at"])

	// a signed-in session sees it and cancels it
	require.NotEmpty(t, me(p.access)["totp_reset_due_at"])
	resp = e2ekit.Call(t, "DELETE", e2ekit.AuthURL+"/api/auth/v1/me/totp/reset", nil, e2ekit.Bearer(p.access))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	require.Nil(t, resp.Map(t)["totp_reset_due_at"])
	require.Equal(t, true, resp.Map(t)["totp_enabled"])
	e2ekit.WaitMail(t, p.email, "reset cancelled")
	resp = e2ekit.Call(t, "DELETE", e2ekit.AuthURL+"/api/auth/v1/me/totp/reset", nil, e2ekit.Bearer(p.access))
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)

	// a password change cancels it too
	resp = reset(p.mfaToken(t))
	require.Equal(t, 202, resp.Status, "%s", resp.Raw)
	ch := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/me/password", map[string]any{"old_password": p.password, "new_password": "N3wPassw0rd!"}, e2ekit.Bearer(p.access))
	require.Equal(t, 200, ch.Status, "%s", ch.Raw)
	require.Nil(t, me(ch.Map(t)["access_token"].(string))["totp_reset_due_at"])
}

func mustTime(t *testing.T, v any) time.Time {
	t.Helper()
	s, ok := v.(string)
	require.True(t, ok, "want a time, got %v", v)
	tm, err := time.Parse(time.RFC3339, s)
	require.NoError(t, err)
	return tm
}
