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

// A sensitive action needs a fresh TOTP code (step-up): the grant is asked
// for after the permission, lasts five minutes, belongs to the client that
// typed the code and ends with the admin's sessions.
func TestStepUp(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-stepup")
	operator, viewer := signedIn(t, "operator"), signedIn(t, "viewer")
	ban := map[string]any{"status": "banned", "reason": "e2e step-up"}
	unban := map[string]any{"status": "active", "reason": "e2e step-up"}
	status := "/members/" + p.ID + "/status"

	// without a grant: refused, but the permission is checked first
	resp := call(t, "PUT", status, ban, operator)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "StepUpRequired", resp.Error.Code)
	resp = call(t, "POST", "/members/"+p.ID+"/wallet/adjust", map[string]any{"kind": "correction", "amount": 100,
		"reason": "e2e", "idempotency_key": "e2e-" + strconv.FormatInt(time.Now().UnixNano(), 36)}, operator)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "StepUpRequired", resp.Error.Code)
	resp = call(t, "PUT", status, ban, viewer)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)

	// a wrong code opens nothing
	resp = call(t, "POST", "/me/step-up", map[string]any{"code": "12"}, operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	old, err := security.TOTPCode(operator.Secret, security.TOTPStep(time.Now())-10)
	require.NoError(t, err)
	resp = call(t, "POST", "/me/step-up", map[string]any{"code": old}, operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidOTP", resp.Error.Code)
	operator.StepUp = "not-a-grant"
	resp = call(t, "PUT", status, ban, operator)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "StepUpRequired", resp.Error.Code)
	operator.StepUp = ""

	// a right code: five minutes of sensitive actions
	elevate(t, operator)
	require.NotEmpty(t, operator.StepUp)
	require.WithinDuration(t, time.Now().Add(5*time.Minute), operator.StepUpUntil, 30*time.Second)
	resp = call(t, "PUT", status, ban, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	resp = call(t, "PUT", status, unban, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	logs := auditsOf(t, "admin.step_up", "admin", operator.ID)
	require.Len(t, logs, 1, "audit")
	require.Equal(t, operator.ID, logs[0].AdminID, "audit")

	// another session of the same admin has no grant
	other := &Admin{Email: operator.Email, Password: operator.Password, Secret: operator.Secret}
	finish(t, other, login(t, other.Email, other.Password))
	resp = call(t, "PUT", status, ban, other)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "StepUpRequired", resp.Error.Code)

	// a password change ends the admin's sessions, and with them the grant
	r, _ := raw(t, "PUT", "/me/password", map[string]any{"current_password": operator.Password,
		"new_password": "N3wPassword9"}, operator.auth(), nil)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var sess session
	r.Into(t, &sess)
	operator.Access, operator.Password = sess.AccessToken, "N3wPassword9"
	resp = call(t, "PUT", status, ban, operator)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "StepUpRequired", resp.Error.Code)
}
