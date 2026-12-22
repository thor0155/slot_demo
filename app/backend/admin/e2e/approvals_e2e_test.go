//go:build e2e

package e2e

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"

	"github.com/stretchr/testify/require"
)

type adjustRequest struct {
	ID          string `json:"id"`
	MemberID    string `json:"member_id"`
	Kind        string `json:"kind"`
	Amount      int64  `json:"amount"`
	Status      string `json:"status"`
	RequestedBy string `json:"requested_by"`
	DecidedBy   string `json:"decided_by"`
	LedgerID    string `json:"ledger_id"`
	Decision    string `json:"decision_reason"`
}

func asked(t *testing.T, r e2ekit.Resp) adjustRequest {
	t.Helper()
	require.Equal(t, 202, r.Status, "%s", r.Raw)
	var q adjustRequest
	r.Into(t, &q)
	require.Equal(t, "pending", q.Status, "%s", r.Raw)
	return q
}

// pendingIDs lists the requests waiting for a second admin.
func pendingIDs(t *testing.T, a *Admin) map[string]bool {
	t.Helper()
	r := call(t, "GET", "/approvals?size=100", nil, a)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var list []adjustRequest
	r.Into(t, &list)
	ids := map[string]bool{}
	for _, q := range list {
		ids[q.ID] = true
	}
	return ids
}

// Over the threshold (10,000 credits) an adjustment is a request: another
// admin who could make it approves it, and only that moves the money; or
// rejects it, with a reason. Both steps are audited.
func TestAdjustApproval(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-appr")
	operator, other, fin, viewer := signedIn(t, "operator"), signedIn(t, "operator"), signedIn(t, "finance"), signedIn(t, "viewer")
	super := superAdmin(t)
	before := e2ekit.Balance(t, p)
	key := "e2e-" + strconv.FormatInt(time.Now().UnixNano(), 36)

	q := asked(t, adjust(t, operator, p.ID, 20000*credit, key))
	require.Equal(t, operator.ID, q.RequestedBy)
	require.EqualValues(t, 20000*credit, q.Amount)
	require.EqualValues(t, before, e2ekit.Balance(t, p), "asking moves no money")
	require.EqualValues(t, 1, auditCount(t, "wallet.adjust_request", p.ID))
	// a retry answers the same request; the key of another adjustment is refused
	require.Equal(t, q.ID, asked(t, adjust(t, operator, p.ID, 20000*credit, key)).ID)
	require.EqualValues(t, 1, auditCount(t, "wallet.adjust_request", p.ID))
	resp := adjust(t, operator, p.ID, 30000*credit, key)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)

	require.True(t, pendingIDs(t, other)[q.ID], "pending list")
	resp = call(t, "GET", "/approvals", nil, viewer)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)

	approve := "/approvals/" + q.ID + "/approve"
	// never by whoever asked; never by a role that could not make it
	resp = sensitive(t, "POST", approve, nil, operator)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "OwnRequest", resp.Error.Code)
	resp = sensitive(t, "POST", approve, nil, fin)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "BonusOnly", resp.Error.Code)
	// approving moves money: a fresh TOTP code, as adjusting needs
	other.StepUp = ""
	resp = call(t, "POST", approve, nil, other)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "StepUpRequired", resp.Error.Code)
	require.EqualValues(t, before, e2ekit.Balance(t, p))

	r := sensitive(t, "POST", approve, nil, other)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var done adjustRequest
	r.Into(t, &done)
	require.Equal(t, "approved", done.Status, "%s", r.Raw)
	require.Equal(t, other.ID, done.DecidedBy, "%s", r.Raw)
	require.NotEmpty(t, done.LedgerID, "%s", r.Raw)
	require.EqualValues(t, before+20000*credit, e2ekit.Balance(t, p))
	logs := auditsOf(t, "wallet.adjust", "member", p.ID)
	require.Len(t, logs, 1)
	require.Equal(t, other.ID, logs[0].AdminID)
	var after map[string]any
	require.NoError(t, json.Unmarshal(logs[0].After, &after))
	require.Equal(t, q.ID, after["request_id"], "audit: %s", logs[0].After)
	require.Equal(t, operator.ID, after["requested_by"], "audit: %s", logs[0].After)
	// a retry answers the request again, moving nothing
	r = sensitive(t, "POST", approve, nil, super)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.Equal(t, done.LedgerID, r.Map(t)["ledger_id"], "%s", r.Raw)
	require.EqualValues(t, before+20000*credit, e2ekit.Balance(t, p))
	require.EqualValues(t, 1, auditCount(t, "wallet.adjust", p.ID))
	resp = call(t, "POST", "/approvals/"+q.ID+"/reject", map[string]any{"reason": "late"}, super)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "RequestClosed", resp.Error.Code)
	require.False(t, pendingIDs(t, other)[q.ID], "approved: not pending")

	// rejected with a reason, by another admin or by whoever asked
	q = asked(t, bonus(t, fin, p.ID, 15000*credit, key+"-b"))
	resp = call(t, "POST", "/approvals/"+q.ID+"/reject", map[string]any{"reason": ""}, other)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	r = call(t, "POST", "/approvals/"+q.ID+"/reject", map[string]any{"reason": "no campaign"}, other)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.Equal(t, "rejected", r.Map(t)["status"], "%s", r.Raw)
	require.Equal(t, "no campaign", r.Map(t)["decision_reason"], "%s", r.Raw)
	resp = sensitive(t, "POST", "/approvals/"+q.ID+"/approve", nil, super)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "RequestClosed", resp.Error.Code)
	q = asked(t, adjust(t, operator, p.ID, -15000*credit, key+"-w"))
	r = call(t, "POST", "/approvals/"+q.ID+"/reject", map[string]any{"reason": "typo"}, operator)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.EqualValues(t, 2, auditCount(t, "wallet.adjust_reject", p.ID))
	require.EqualValues(t, before+20000*credit, e2ekit.Balance(t, p))

	// the money is checked when it moves: a debit past the balance waits on
	q = asked(t, adjust(t, super, p.ID, -(before+20000*credit+1), key+"-neg"))
	resp = sensitive(t, "POST", "/approvals/"+q.ID+"/approve", nil, other)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InsufficientBalance", resp.Error.Code)
	require.True(t, pendingIDs(t, other)[q.ID], "a failed approval leaves it pending")
	r = call(t, "POST", "/approvals/"+q.ID+"/reject", map[string]any{"reason": "too much"}, super)
	require.Equal(t, 200, r.Status, "%s", r.Raw)

	r = call(t, "GET", "/approvals?status=bogus", nil, other)
	require.Equal(t, 400, r.Status, "%s", r.Raw)
	r = sensitive(t, "POST", "/approvals/999999999/approve", nil, other)
	require.Equal(t, 404, r.Status, "%s", r.Raw)
	require.Equal(t, "NotFound", r.Error.Code)
}
