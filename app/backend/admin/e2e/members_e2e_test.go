//go:build e2e

package e2e

import (
	"encoding/json"
	"net/url"
	"strconv"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
	authv1 "slotdemo/pkg/pb/slotdemo/auth/v1"

	"github.com/stretchr/testify/require"
)

var paymentURL = e2ekit.Env("PAYMENT_URL", "http://localhost:8086")

const credit = 100 // cents

type member struct {
	ID           string `json:"id"`
	Email        string `json:"email"`
	Status       string `json:"status"`
	TotpEnabled  bool   `json:"totp_enabled"`
	RecentLogins []struct {
		Result string `json:"result"`
	} `json:"recent_logins"`
	Wallet *struct {
		Balance int64 `json:"balance"`
	} `json:"wallet"`
}

type ledgerEntry struct {
	ID           string `json:"id"`
	UserID       string `json:"user_id"`
	Type         string `json:"type"`
	Amount       int64  `json:"amount"`
	BalanceAfter int64  `json:"balance_after"`
	Operator     string `json:"operator"`
	Remark       string `json:"remark"`
}

// total reads the page total of a list answer.
func total(t *testing.T, r e2ekit.Resp) int64 {
	t.Helper()
	var env struct {
		Page struct{ Total int64 } `json:"page"`
	}
	require.NoError(t, json.Unmarshal(r.Raw, &env))
	return env.Page.Total
}

// signedIn creates an admin with role and signs them in.
func signedIn(t *testing.T, role string) *Admin {
	t.Helper()
	a := newAdmin(t, role)
	signIn(t, a)
	return a
}

func getMember(t *testing.T, a *Admin, id string) member {
	t.Helper()
	r := call(t, "GET", "/members/"+id, nil, a)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var m member
	r.Into(t, &m)
	return m
}

func auditCount(t *testing.T, action, target string) int64 {
	t.Helper()
	r := call(t, "GET", "/audit-logs?action="+action+"&target_type=member&target_id="+target, nil, superAdmin(t))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	return total(t, r)
}

func TestMemberListAndDetail(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-mem")
	viewer := signedIn(t, "viewer")

	r := call(t, "GET", "/members?keyword="+url.QueryEscape(p.Email), nil, viewer)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var list []member
	r.Into(t, &list)
	require.Len(t, list, 1, "members: %s", r.Raw)
	require.EqualValues(t, p.ID, list[0].ID, "members: %s", r.Raw)
	require.Equal(t, "active", list[0].Status, "members: %s", r.Raw)
	require.EqualValues(t, 1, total(t, r), "members: %s", r.Raw)

	m := getMember(t, viewer, p.ID)
	require.NotNil(t, m.Wallet, "member: %+v", m)
	require.EqualValues(t, e2ekit.Balance(t, p), m.Wallet.Balance, "member")
	require.NotEmpty(t, m.RecentLogins, "member: %+v", m)
	resp := call(t, "GET", "/members/999999999999", nil, viewer)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
	resp = call(t, "GET", "/members/0", nil, viewer)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = call(t, "GET", "/members?status=bogus", nil, viewer)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = call(t, "GET", "/members", nil, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
}

// A pending member has no wallet yet: reading one would open it, with the
// signup bonus, before the member is verified.
func TestPendingMemberHasNoWallet(t *testing.T) {
	email := e2ekit.UniqueEmail("adm-pend")
	resp := e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register",
		map[string]any{"email": email, "password": e2ekit.Password, "nickname": "Pending"}, nil)
	require.Equal(t, 202, resp.Status, "%s", resp.Raw)
	super := superAdmin(t)
	r := call(t, "GET", "/members?status=pending&keyword="+url.QueryEscape(email), nil, super)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var list []member
	r.Into(t, &list)
	require.Len(t, list, 1, "pending member: %s", r.Raw)
	m := getMember(t, super, list[0].ID)
	require.Equal(t, "pending", m.Status, "pending member")
	require.Nil(t, m.Wallet, "pending member: %s", r.Raw)
	resp = sensitive(t, "POST", "/members/"+list[0].ID+"/wallet/adjust", map[string]any{
		"kind": "correction", "amount": 100, "reason": "e2e", "idempotency_key": "pending-" + list[0].ID}, super)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "MemberNotVerified", resp.Error.Code)
	resp = sensitive(t, "PUT", "/members/"+list[0].ID+"/status",
		map[string]any{"status": "banned", "reason": "e2e"}, super)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
}

func TestBanAndUnban(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-ban")
	viewer, operator := signedIn(t, "viewer"), signedIn(t, "operator")
	path := "/members/" + p.ID + "/status"

	resp := sensitive(t, "PUT", path, map[string]any{"status": "banned", "reason": "e2e"}, viewer)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
	resp = sensitive(t, "PUT", path, map[string]any{"status": "banned"}, operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = sensitive(t, "PUT", path, map[string]any{"status": "banned", "reason": "  "}, operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = sensitive(t, "PUT", path, map[string]any{"status": "pending", "reason": "e2e"}, operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)

	r := sensitive(t, "PUT", path, map[string]any{"status": "banned", "reason": "chargeback"}, operator)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.Equal(t, "banned", r.Map(t)["status"], "ban: %s", r.Raw)
	// the ban ends the player's sessions at once
	resp = e2ekit.Call(t, "GET", e2ekit.AuthURL+"/api/auth/v1/me", nil, e2ekit.Bearer(p.Access))
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
	// banning again changes nothing and records nothing
	resp = sensitive(t, "PUT", path, map[string]any{"status": "banned", "reason": "again"}, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	require.EqualValues(t, 1, auditCount(t, "member.status", p.ID), "audit entries after the ban")

	resp = sensitive(t, "PUT", path, map[string]any{"status": "active", "reason": "resolved"}, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	require.Equal(t, "active", getMember(t, operator, p.ID).Status, "unban")
	r = call(t, "GET", "/audit-logs?action=member.status&target_type=member&target_id="+p.ID, nil, superAdmin(t))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var logs []struct {
		AdminID string          `json:"admin_id"`
		Before  json.RawMessage `json:"before"`
		After   json.RawMessage `json:"after"`
		Reason  string          `json:"reason"`
	}
	r.Into(t, &logs)
	require.Len(t, logs, 2, "audit: %s", r.Raw)
	require.EqualValues(t, operator.ID, logs[0].AdminID, "audit: %s", r.Raw)
	require.Equal(t, "resolved", logs[0].Reason, "audit: %s", r.Raw)
	require.Equal(t, `{"status":"active"}`, string(logs[0].After), "audit: %s", r.Raw)
	require.Equal(t, `{"status":"active"}`, string(logs[1].Before), "audit: %s", r.Raw)
}

func adjust(t *testing.T, a *Admin, id string, amount int64, key string) e2ekit.Resp {
	t.Helper()
	return sensitive(t, "POST", "/members/"+id+"/wallet/adjust",
		map[string]any{"kind": "correction", "amount": amount, "reason": "e2e correction", "idempotency_key": key}, a)
}

func bonus(t *testing.T, a *Admin, id string, amount int64, key string) e2ekit.Resp {
	t.Helper()
	return sensitive(t, "POST", "/members/"+id+"/wallet/adjust",
		map[string]any{"kind": "bonus", "amount": amount, "reason": "e2e bonus", "idempotency_key": key}, a)
}

func TestWalletAdjust(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-adj")
	viewer, operator, super := signedIn(t, "viewer"), signedIn(t, "operator"), superAdmin(t)
	before := e2ekit.Balance(t, p)
	// the admin web reads its form's limit from the admin's own view
	for _, tc := range []struct {
		a                *Admin
		limit, threshold any
	}{{operator, float64(100000), float64(10000)}, {super, nil, float64(10000)}, {viewer, nil, nil}} {
		r := call(t, "GET", "/me", nil, tc.a)
		require.Equal(t, 200, r.Status, "%s", r.Raw)
		require.EqualValues(t, tc.limit, r.Map(t)["adjust_limit"], "adjust_limit of %s", tc.a.Email)
		require.EqualValues(t, tc.threshold, r.Map(t)["approval_threshold"], "approval_threshold of %s", tc.a.Email)
	}
	key := "e2e-" + strconv.FormatInt(time.Now().UnixNano(), 36)

	resp := adjust(t, viewer, p.ID, 500*credit, key)
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Forbidden", resp.Error.Code)
	resp = adjust(t, operator, p.ID, 0, key)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = adjust(t, operator, p.ID, 500*credit, "short")
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = sensitive(t, "POST", "/members/"+p.ID+"/wallet/adjust",
		map[string]any{"kind": "correction", "amount": 100, "idempotency_key": key}, operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = sensitive(t, "POST", "/members/"+p.ID+"/wallet/adjust",
		map[string]any{"amount": 100, "reason": "e2e", "idempotency_key": key}, operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = sensitive(t, "POST", "/members/"+p.ID+"/wallet/adjust",
		map[string]any{"kind": "gift", "amount": 100, "reason": "e2e", "idempotency_key": key}, operator)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)

	r := adjust(t, operator, p.ID, 500*credit, key)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var e ledgerEntry
	r.Into(t, &e)
	require.Equal(t, "admin_adjust", e.Type, "entry")
	require.EqualValues(t, 500*credit, e.Amount, "entry")
	require.EqualValues(t, before+500*credit, e.BalanceAfter, "entry")
	require.Equal(t, "admin:"+operator.ID, e.Operator, "entry")
	require.Equal(t, "e2e correction", e.Remark, "entry")
	// a retry (the answer lost, say) is applied and recorded once
	r = adjust(t, operator, p.ID, 500*credit, key)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var again ledgerEntry
	r.Into(t, &again)
	require.EqualValues(t, e.ID, again.ID, "retry")
	require.EqualValues(t, before+500*credit, e2ekit.Balance(t, p), "retry")
	require.EqualValues(t, 1, auditCount(t, "wallet.adjust", p.ID), "audit entries")
	// the same key for another adjustment is a conflict
	resp = adjust(t, operator, p.ID, 1*credit, key)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)

	// an operator is limited to 100,000 credits per entry, either way; over
	// 10,000 credits an adjustment waits for a second admin (TestAdjustApproval)
	for _, amount := range []int64{100000 * credit, -100000 * credit} {
		resp = adjust(t, operator, p.ID, amount, key+"-max"+strconv.FormatInt(amount, 36))
		require.Equal(t, 202, resp.Status, "%s", resp.Raw)
		require.Equal(t, "pending", resp.Map(t)["status"], "%s", resp.Raw)
	}
	resp = adjust(t, operator, p.ID, 100000*credit+1, key+"-over")
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "AdjustLimitExceeded", resp.Error.Code)
	resp = adjust(t, operator, p.ID, -100000*credit-1, key+"-overd")
	require.Equal(t, 403, resp.Status, "%s", resp.Raw)
	require.Equal(t, "AdjustLimitExceeded", resp.Error.Code)
	// a super admin is not limited, but asks too
	resp = adjust(t, super, p.ID, 150000*credit, key+"-big")
	require.Equal(t, 202, resp.Status, "%s", resp.Raw)
	r = adjust(t, super, p.ID, -200*credit, key+"-d")
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var d ledgerEntry
	r.Into(t, &d)

	require.EqualValues(t, before+300*credit, getMember(t, viewer, p.ID).Wallet.Balance, "wallet")
	r = call(t, "GET", "/members/"+p.ID+"/wallet", nil, viewer)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.EqualValues(t, float64(before+300*credit), r.Map(t)["balance"], "wallet: %s", r.Raw)

	// the ledger query shows the adjustments, newest first
	r = call(t, "GET", "/ledger?type=admin_adjust&user_id="+p.ID+"&size=10", nil, viewer)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var entries []ledgerEntry
	r.Into(t, &entries)
	require.EqualValues(t, 2, total(t, r), "ledger: %s", r.Raw)
	require.Len(t, entries, 2, "ledger: %s", r.Raw)
	require.EqualValues(t, d.ID, entries[0].ID, "ledger: %s", r.Raw)
	require.EqualValues(t, e.ID, entries[1].ID, "ledger: %s", r.Raw)
	resp = call(t, "GET", "/ledger?type=bogus", nil, viewer)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)

	// a bonus is a credit of its own ledger type, so the reports count it
	// against NGR; it cannot take money away
	resp = bonus(t, operator, p.ID, -1*credit, key+"-bonusd")
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	r = bonus(t, operator, p.ID, 20*credit, key+"-bonus")
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var b ledgerEntry
	r.Into(t, &b)
	require.Equal(t, "bonus", b.Type, "bonus")
	require.EqualValues(t, 20*credit, b.Amount, "bonus")
	require.EqualValues(t, before+320*credit, b.BalanceAfter, "bonus")
	require.Equal(t, "e2e bonus", b.Remark, "bonus")
	// the key of a correction cannot be reused for a bonus
	resp = bonus(t, operator, p.ID, 500*credit, key)
	require.Equal(t, 409, resp.Status, "%s", resp.Raw)
	require.Equal(t, "Conflict", resp.Error.Code)
	r = call(t, "GET", "/ledger?type=bonus&user_id="+p.ID, nil, viewer)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.EqualValues(t, 1, total(t, r), "bonus ledger: %s", r.Raw)
	resp = adjust(t, operator, "999999999999", 1*credit, key+"-nobody")
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
}

func TestRecordQueries(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-rec")
	viewer := signedIn(t, "viewer")

	r := e2ekit.Call(t, "POST", paymentURL+"/api/payment/v1/orders", map[string]any{"pack": "pack_100"}, e2ekit.Bearer(p.Access))
	require.Equal(t, 201, r.Status, "%s", r.Raw)
	orderID := r.Map(t)["id"].(string)

	r = call(t, "GET", "/payments?user_id="+p.ID, nil, viewer)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var orders []struct {
		ID     string `json:"id"`
		UserID string `json:"user_id"`
		Status string `json:"status"`
		Amount int64  `json:"amount"`
	}
	r.Into(t, &orders)
	require.Len(t, orders, 1, "payments: %s", r.Raw)
	require.EqualValues(t, orderID, orders[0].ID, "payments: %s", r.Raw)
	require.EqualValues(t, p.ID, orders[0].UserID, "payments: %s", r.Raw)
	require.Equal(t, "pending", orders[0].Status, "payments: %s", r.Raw)
	require.EqualValues(t, 100, orders[0].Amount, "payments: %s", r.Raw)
	r = call(t, "GET", "/payments?id="+orderID+"&status=credited", nil, viewer)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.EqualValues(t, 0, total(t, r), "payments by status: %s", r.Raw)
	resp := call(t, "GET", "/payments?status=bogus", nil, viewer)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)

	r = call(t, "GET", "/rounds?user_id="+p.ID, nil, viewer)
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	require.EqualValues(t, 0, total(t, r), "rounds of a new player: %s", r.Raw)
	resp = call(t, "GET", "/rounds/999999999999", nil, viewer)
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)
	resp = call(t, "GET", "/rounds?from=yesterday", nil, viewer)
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	require.Equal(t, "InvalidRequest", resp.Error.Code)
	resp = call(t, "GET", "/payments", nil, nil)
	require.Equal(t, 401, resp.Status, "%s", resp.Raw)
}

// A ban auth applied but admin failed to record (the audit write failed)
// is recorded when the admin retries, though the retry changes nothing.
func TestBanRetryRecordsALostEntry(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-lost")
	operator := signedIn(t, "operator")
	path := "/members/" + p.ID + "/status"
	authStatus := func(status authv1.UserStatus) {
		t.Helper()
		e2ekit.SetUserStatus(t, p.ID, status)
	}
	type entry struct {
		Before json.RawMessage `json:"before"`
		After  json.RawMessage `json:"after"`
		Reason string          `json:"reason"`
	}
	entries := func() []entry {
		t.Helper()
		r := call(t, "GET", "/audit-logs?action=member.status&target_type=member&target_id="+p.ID, nil, superAdmin(t))
		require.Equal(t, 200, r.Status, "%s", r.Raw)
		var out []entry
		r.Into(t, &out)
		return out
	}

	// an active member never banned: unbanning changes and records nothing
	resp := sensitive(t, "PUT", path, map[string]any{"status": "active", "reason": "noop"}, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	require.Len(t, entries(), 0, "entries after a no-op")

	// the ban is applied, its entry lost; the retry records it
	authStatus(authv1.UserStatus_USER_STATUS_BANNED)
	resp = sensitive(t, "PUT", path, map[string]any{"status": "banned", "reason": "retry"}, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	got := entries()
	require.Len(t, got, 1, "recovered ban")
	require.Equal(t, `{"status":"active"}`, string(got[0].Before), "recovered ban")
	require.Equal(t, `{"status":"banned"}`, string(got[0].After), "recovered ban")
	require.Equal(t, "retry", got[0].Reason, "recovered ban")
	// once recorded, another retry records nothing
	resp = sensitive(t, "PUT", path, map[string]any{"status": "banned", "reason": "again"}, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	require.Len(t, entries(), 1, "entries after a second retry")

	// the same for an unban
	authStatus(authv1.UserStatus_USER_STATUS_ACTIVE)
	resp = sensitive(t, "PUT", path, map[string]any{"status": "active", "reason": "retry unban"}, operator)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	got = entries()
	require.Len(t, got, 2, "recovered unban")
	require.Equal(t, `{"status":"banned"}`, string(got[0].Before), "recovered unban")
	require.Equal(t, `{"status":"active"}`, string(got[0].After), "recovered unban")
}
