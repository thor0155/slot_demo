//go:build e2e

package e2e

import (
	"strconv"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/security"
)

// withTOTP turns two-step verification on for p through auth.
func withTOTP(t *testing.T, p e2ekit.Player) {
	t.Helper()
	me := e2ekit.AuthURL + "/api/auth/v1/me/totp"
	r := e2ekit.Call(t, "POST", me+"/setup", nil, e2ekit.Bearer(p.Access))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	secret := r.Map(t)["secret"].(string)
	code, err := security.TOTPCode(secret, security.TOTPStep(time.Now()))
	require.NoError(t, err)
	r = e2ekit.Call(t, "POST", me+"/enable", map[string]any{"code": code}, e2ekit.Bearer(p.Access))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
}

// A member who lost the authenticator and every recovery code gets back in
// through support: an admin with the permission, a fresh code of their own
// (step-up) and a reason turns the member's TOTP off.
func TestMemberTOTPReset(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-totp")
	withTOTP(t, p)
	viewer, operator := signedIn(t, "viewer"), signedIn(t, "operator")
	path := "/members/" + p.ID + "/totp/reset"
	key := "e2e-totp-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	req := func(reason string) map[string]any { return map[string]any{"reason": reason, "idempotency_key": key} }

	resp := sensitive(t, "POST", path, req("e2e"), viewer)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
	resp = call(t, "POST", path, req("e2e"), operator)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "StepUpRequired", resp.Error.Code)
	resp = sensitive(t, "POST", path, req("  "), operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = sensitive(t, "POST", path, map[string]any{"reason": "e2e"}, operator)
	require.Equal(t, 400, resp.Status, "a key is required: %s", resp.Raw)
	resp = sensitive(t, "POST", "/members/999999999999/totp/reset", map[string]any{"reason": "e2e",
		"idempotency_key": key + "-none"}, operator)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)

	r := sensitive(t, "POST", path, req("ID checked on a video call"), operator)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.Equal(t, false, r.Map(t)["totp_enabled"], "%s", r.Raw)
	require.Equal(t, false, getMember(t, operator, p.ID).TotpEnabled)

	// audited, the member mailed, every session ended
	logs := auditsOf(t, "member.totp_reset", "member", p.ID)
	require.Len(t, logs, 1, "audit")
	require.Equal(t, operator.ID, logs[0].AdminID, "audit")
	require.Equal(t, "ID checked on a video call", logs[0].Reason, "audit")
	require.JSONEq(t, `{"totp_enabled":false,"idempotency_key":"`+key+`"}`, string(logs[0].After), "audit")
	require.Contains(t, e2ekit.WaitMail(t, p.Email, "Two-step verification was turned off"), "support turned two-step verification off")
	me := e2ekit.Call(t, "GET", e2ekit.AuthURL+"/api/auth/v1/me", nil, e2ekit.Bearer(p.Access))
	require.Equal(t, 401, me.Status, "%s", me.Raw)

	// the password alone signs in now
	in := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/login", map[string]any{"email": p.Email, "password": e2ekit.Password}, nil)
	require.Equal(t, 200, in.Status, "%s", in.Raw)
	require.Equal(t, false, in.Map(t)["mfa_required"], "%s", in.Raw)

	// a retry of the dialog (its answer lost, say) finds the reset: one entry
	r = sensitive(t, "POST", path, req("ID checked on a video call"), operator)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.Len(t, auditsOf(t, "member.totp_reset", "member", p.ID), 1, "audit after a retry")
	// the key is this member's
	other := e2ekit.NewPlayer(t, "adm-totp2")
	resp = sensitive(t, "POST", "/members/"+other.ID+"/totp/reset", req("e2e"), operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)

	// a new reset finds nothing to do
	resp = sensitive(t, "POST", path, map[string]any{"reason": "again", "idempotency_key": key + "-2"}, operator)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
}
