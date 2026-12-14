//go:build e2e

package e2e

import (
	"encoding/json"
	"net/url"
	"strconv"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
)

var paymentURL = e2ekit.Env("PAYMENT_URL", "http://localhost:8086")

const credit = 100 // cents

type member struct {
	ID           string `json:"id"`
	Email        string `json:"email"`
	Status       string `json:"status"`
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
	if err := json.Unmarshal(r.Raw, &env); err != nil {
		t.Fatal(err)
	}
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
	e2ekit.Expect(t, r, 200, "")
	var m member
	r.Into(t, &m)
	return m
}

func auditCount(t *testing.T, action, target string) int64 {
	t.Helper()
	r := call(t, "GET", "/audit-logs?action="+action+"&target_type=member&target_id="+target, nil, superAdmin(t))
	e2ekit.Expect(t, r, 200, "")
	return total(t, r)
}

func TestMemberListAndDetail(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-mem")
	viewer := signedIn(t, "viewer")

	r := call(t, "GET", "/members?keyword="+url.QueryEscape(p.Email), nil, viewer)
	e2ekit.Expect(t, r, 200, "")
	var list []member
	r.Into(t, &list)
	if len(list) != 1 || list[0].ID != p.ID || list[0].Status != "active" || total(t, r) != 1 {
		t.Fatalf("members: %s", r.Raw)
	}

	m := getMember(t, viewer, p.ID)
	if m.Wallet == nil || m.Wallet.Balance != e2ekit.Balance(t, p) || len(m.RecentLogins) == 0 {
		t.Fatalf("member: %+v", m)
	}
	e2ekit.Expect(t, call(t, "GET", "/members/999999999999", nil, viewer), 404, "NotFound")
	e2ekit.Expect(t, call(t, "GET", "/members/0", nil, viewer), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "GET", "/members?status=bogus", nil, viewer), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "GET", "/members", nil, nil), 401, "")
}

// A pending member has no wallet yet: reading one would open it, with the
// signup bonus, before the member is verified.
func TestPendingMemberHasNoWallet(t *testing.T) {
	email := e2ekit.UniqueEmail("adm-pend")
	e2ekit.Expect(t, e2ekit.Call(t, "POST", e2ekit.AuthURL+"/api/auth/v1/register",
		map[string]any{"email": email, "password": e2ekit.Password, "nickname": "Pending"}, nil), 202, "")
	super := superAdmin(t)
	r := call(t, "GET", "/members?status=pending&keyword="+url.QueryEscape(email), nil, super)
	e2ekit.Expect(t, r, 200, "")
	var list []member
	r.Into(t, &list)
	if len(list) != 1 {
		t.Fatalf("pending member: %s", r.Raw)
	}
	if m := getMember(t, super, list[0].ID); m.Status != "pending" || m.Wallet != nil {
		t.Fatalf("pending member: %+v", m)
	}
	e2ekit.Expect(t, call(t, "POST", "/members/"+list[0].ID+"/wallet/adjust", map[string]any{
		"kind": "correction", "amount": 100, "reason": "e2e", "idempotency_key": "pending-" + list[0].ID}, super), 409, "Conflict")
	e2ekit.Expect(t, call(t, "PUT", "/members/"+list[0].ID+"/status",
		map[string]any{"status": "banned", "reason": "e2e"}, super), 409, "Conflict")
}

func TestBanAndUnban(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-ban")
	viewer, operator := signedIn(t, "viewer"), signedIn(t, "operator")
	path := "/members/" + p.ID + "/status"

	e2ekit.Expect(t, call(t, "PUT", path, map[string]any{"status": "banned", "reason": "e2e"}, viewer), 403, "Forbidden")
	e2ekit.Expect(t, call(t, "PUT", path, map[string]any{"status": "banned"}, operator), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "PUT", path, map[string]any{"status": "banned", "reason": "  "}, operator), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "PUT", path, map[string]any{"status": "pending", "reason": "e2e"}, operator), 400, "InvalidRequest")

	r := call(t, "PUT", path, map[string]any{"status": "banned", "reason": "chargeback"}, operator)
	e2ekit.Expect(t, r, 200, "")
	if r.Map(t)["status"] != "banned" {
		t.Fatalf("ban: %s", r.Raw)
	}
	// the ban ends the player's sessions at once
	e2ekit.Expect(t, e2ekit.Call(t, "GET", e2ekit.AuthURL+"/api/auth/v1/me", nil, e2ekit.Bearer(p.Access)), 401, "")
	// banning again changes nothing and records nothing
	e2ekit.Expect(t, call(t, "PUT", path, map[string]any{"status": "banned", "reason": "again"}, operator), 200, "")
	if n := auditCount(t, "member.status", p.ID); n != 1 {
		t.Fatalf("audit entries after the ban: %d", n)
	}

	e2ekit.Expect(t, call(t, "PUT", path, map[string]any{"status": "active", "reason": "resolved"}, operator), 200, "")
	if m := getMember(t, operator, p.ID); m.Status != "active" {
		t.Fatalf("unban: %+v", m)
	}
	r = call(t, "GET", "/audit-logs?action=member.status&target_type=member&target_id="+p.ID, nil, superAdmin(t))
	e2ekit.Expect(t, r, 200, "")
	var logs []struct {
		AdminID string          `json:"admin_id"`
		Before  json.RawMessage `json:"before"`
		After   json.RawMessage `json:"after"`
		Reason  string          `json:"reason"`
	}
	r.Into(t, &logs)
	if len(logs) != 2 || logs[0].AdminID != operator.ID || logs[0].Reason != "resolved" ||
		string(logs[0].After) != `{"status":"active"}` || string(logs[1].Before) != `{"status":"active"}` {
		t.Fatalf("audit: %s", r.Raw)
	}
}

func adjust(t *testing.T, a *Admin, id string, amount int64, key string) e2ekit.Resp {
	t.Helper()
	return call(t, "POST", "/members/"+id+"/wallet/adjust",
		map[string]any{"kind": "correction", "amount": amount, "reason": "e2e correction", "idempotency_key": key}, a)
}

func bonus(t *testing.T, a *Admin, id string, amount int64, key string) e2ekit.Resp {
	t.Helper()
	return call(t, "POST", "/members/"+id+"/wallet/adjust",
		map[string]any{"kind": "bonus", "amount": amount, "reason": "e2e bonus", "idempotency_key": key}, a)
}

func TestWalletAdjust(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-adj")
	viewer, operator, super := signedIn(t, "viewer"), signedIn(t, "operator"), superAdmin(t)
	before := e2ekit.Balance(t, p)
	// the admin web reads its form's limit from the admin's own view
	for _, tc := range []struct {
		a    *Admin
		want any
	}{{operator, float64(100000)}, {super, nil}, {viewer, nil}} {
		r := call(t, "GET", "/me", nil, tc.a)
		e2ekit.Expect(t, r, 200, "")
		if got := r.Map(t)["adjust_limit"]; got != tc.want {
			t.Fatalf("adjust_limit of %s: %v", tc.a.Email, got)
		}
	}
	key := "e2e-" + strconv.FormatInt(time.Now().UnixNano(), 36)

	e2ekit.Expect(t, adjust(t, viewer, p.ID, 500*credit, key), 403, "Forbidden")
	e2ekit.Expect(t, adjust(t, operator, p.ID, 0, key), 400, "InvalidRequest")
	e2ekit.Expect(t, adjust(t, operator, p.ID, 500*credit, "short"), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "POST", "/members/"+p.ID+"/wallet/adjust",
		map[string]any{"kind": "correction", "amount": 100, "idempotency_key": key}, operator), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "POST", "/members/"+p.ID+"/wallet/adjust",
		map[string]any{"amount": 100, "reason": "e2e", "idempotency_key": key}, operator), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "POST", "/members/"+p.ID+"/wallet/adjust",
		map[string]any{"kind": "gift", "amount": 100, "reason": "e2e", "idempotency_key": key}, operator), 400, "InvalidRequest")

	r := adjust(t, operator, p.ID, 500*credit, key)
	e2ekit.Expect(t, r, 200, "")
	var e ledgerEntry
	r.Into(t, &e)
	if e.Type != "admin_adjust" || e.Amount != 500*credit || e.BalanceAfter != before+500*credit ||
		e.Operator != "admin:"+operator.ID || e.Remark != "e2e correction" {
		t.Fatalf("entry: %+v", e)
	}
	// a retry (the answer lost, say) is applied and recorded once
	r = adjust(t, operator, p.ID, 500*credit, key)
	e2ekit.Expect(t, r, 200, "")
	var again ledgerEntry
	r.Into(t, &again)
	if again.ID != e.ID || e2ekit.Balance(t, p) != before+500*credit {
		t.Fatalf("retry: %+v", again)
	}
	if n := auditCount(t, "wallet.adjust", p.ID); n != 1 {
		t.Fatalf("audit entries: %d", n)
	}
	// the same key for another adjustment is a conflict
	e2ekit.Expect(t, adjust(t, operator, p.ID, 1*credit, key), 409, "Conflict")

	// an operator is limited to 100,000 credits per entry, either way
	e2ekit.Expect(t, adjust(t, operator, p.ID, 100000*credit, key+"-max"), 200, "")
	e2ekit.Expect(t, adjust(t, operator, p.ID, -100000*credit, key+"-maxd"), 200, "")
	e2ekit.Expect(t, adjust(t, operator, p.ID, 100000*credit+1, key+"-over"), 403, "Forbidden")
	e2ekit.Expect(t, adjust(t, operator, p.ID, -100000*credit-1, key+"-overd"), 403, "Forbidden")
	// a super admin is not
	e2ekit.Expect(t, adjust(t, super, p.ID, 150000*credit, key+"-big"), 200, "")
	e2ekit.Expect(t, adjust(t, super, p.ID, -150000*credit, key+"-bigd"), 200, "")
	// a debit cannot take the balance below zero
	e2ekit.Expect(t, adjust(t, super, p.ID, -(before+500*credit+1), key+"-neg"), 409, "InsufficientBalance")

	if m := getMember(t, viewer, p.ID); m.Wallet.Balance != before+500*credit {
		t.Fatalf("wallet: %+v", m.Wallet)
	}
	r = call(t, "GET", "/members/"+p.ID+"/wallet", nil, viewer)
	e2ekit.Expect(t, r, 200, "")
	if r.Map(t)["balance"] != float64(before+500*credit) {
		t.Fatalf("wallet: %s", r.Raw)
	}

	// the ledger query shows the adjustments, newest first
	r = call(t, "GET", "/ledger?type=admin_adjust&user_id="+p.ID+"&size=10", nil, viewer)
	e2ekit.Expect(t, r, 200, "")
	var entries []ledgerEntry
	r.Into(t, &entries)
	if total(t, r) != 5 || len(entries) != 5 || entries[4].ID != e.ID {
		t.Fatalf("ledger: %s", r.Raw)
	}
	e2ekit.Expect(t, call(t, "GET", "/ledger?type=bogus", nil, viewer), 400, "InvalidRequest")

	// a bonus is a credit of its own ledger type, so the reports count it
	// against NGR; it cannot take money away
	e2ekit.Expect(t, bonus(t, operator, p.ID, -1*credit, key+"-bonusd"), 400, "InvalidRequest")
	r = bonus(t, operator, p.ID, 20*credit, key+"-bonus")
	e2ekit.Expect(t, r, 200, "")
	var b ledgerEntry
	r.Into(t, &b)
	if b.Type != "bonus" || b.Amount != 20*credit || b.BalanceAfter != before+520*credit || b.Remark != "e2e bonus" {
		t.Fatalf("bonus: %+v", b)
	}
	// the key of a correction cannot be reused for a bonus
	e2ekit.Expect(t, bonus(t, operator, p.ID, 500*credit, key), 409, "Conflict")
	r = call(t, "GET", "/ledger?type=bonus&user_id="+p.ID, nil, viewer)
	e2ekit.Expect(t, r, 200, "")
	if total(t, r) != 1 {
		t.Fatalf("bonus ledger: %s", r.Raw)
	}
	e2ekit.Expect(t, adjust(t, operator, "999999999999", 1*credit, key+"-nobody"), 404, "NotFound")
}

func TestRecordQueries(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-rec")
	viewer := signedIn(t, "viewer")

	r := e2ekit.Call(t, "POST", paymentURL+"/api/payment/v1/orders", map[string]any{"pack": "pack_100"}, e2ekit.Bearer(p.Access))
	e2ekit.Expect(t, r, 201, "")
	orderID := r.Map(t)["id"].(string)

	r = call(t, "GET", "/payments?user_id="+p.ID, nil, viewer)
	e2ekit.Expect(t, r, 200, "")
	var orders []struct {
		ID     string `json:"id"`
		UserID string `json:"user_id"`
		Status string `json:"status"`
		Amount int64  `json:"amount"`
	}
	r.Into(t, &orders)
	if len(orders) != 1 || orders[0].ID != orderID || orders[0].UserID != p.ID || orders[0].Status != "pending" || orders[0].Amount != 100 {
		t.Fatalf("payments: %s", r.Raw)
	}
	r = call(t, "GET", "/payments?id="+orderID+"&status=credited", nil, viewer)
	e2ekit.Expect(t, r, 200, "")
	if total(t, r) != 0 {
		t.Fatalf("payments by status: %s", r.Raw)
	}
	e2ekit.Expect(t, call(t, "GET", "/payments?status=bogus", nil, viewer), 400, "InvalidRequest")

	r = call(t, "GET", "/rounds?user_id="+p.ID, nil, viewer)
	e2ekit.Expect(t, r, 200, "")
	if total(t, r) != 0 {
		t.Fatalf("rounds of a new player: %s", r.Raw)
	}
	e2ekit.Expect(t, call(t, "GET", "/rounds/999999999999", nil, viewer), 404, "NotFound")
	e2ekit.Expect(t, call(t, "GET", "/rounds?from=yesterday", nil, viewer), 400, "InvalidRequest")
	e2ekit.Expect(t, call(t, "GET", "/payments", nil, nil), 401, "")
}

// A ban auth applied but admin failed to record (the audit write failed)
// is recorded when the admin retries, though the retry changes nothing.
func TestBanRetryRecordsALostEntry(t *testing.T) {
	p := e2ekit.NewPlayer(t, "adm-lost")
	operator := signedIn(t, "operator")
	path := "/members/" + p.ID + "/status"
	authStatus := func(status string) {
		t.Helper()
		e2ekit.Expect(t, e2ekit.Call(t, "PUT", e2ekit.AuthURL+"/internal/v1/users/"+p.ID+"/status",
			map[string]any{"status": status}, e2ekit.Internal(t)), 200, "")
	}
	type entry struct {
		Before json.RawMessage `json:"before"`
		After  json.RawMessage `json:"after"`
		Reason string          `json:"reason"`
	}
	entries := func() []entry {
		t.Helper()
		r := call(t, "GET", "/audit-logs?action=member.status&target_type=member&target_id="+p.ID, nil, superAdmin(t))
		e2ekit.Expect(t, r, 200, "")
		var out []entry
		r.Into(t, &out)
		return out
	}

	// an active member never banned: unbanning changes and records nothing
	e2ekit.Expect(t, call(t, "PUT", path, map[string]any{"status": "active", "reason": "noop"}, operator), 200, "")
	if n := len(entries()); n != 0 {
		t.Fatalf("entries after a no-op: %d", n)
	}

	// the ban is applied, its entry lost; the retry records it
	authStatus("banned")
	e2ekit.Expect(t, call(t, "PUT", path, map[string]any{"status": "banned", "reason": "retry"}, operator), 200, "")
	got := entries()
	if len(got) != 1 || string(got[0].Before) != `{"status":"active"}` || string(got[0].After) != `{"status":"banned"}` || got[0].Reason != "retry" {
		t.Fatalf("recovered ban: %+v", got)
	}
	// once recorded, another retry records nothing
	e2ekit.Expect(t, call(t, "PUT", path, map[string]any{"status": "banned", "reason": "again"}, operator), 200, "")
	if n := len(entries()); n != 1 {
		t.Fatalf("entries after a second retry: %d", n)
	}

	// the same for an unban
	authStatus("active")
	e2ekit.Expect(t, call(t, "PUT", path, map[string]any{"status": "active", "reason": "retry unban"}, operator), 200, "")
	if got := entries(); len(got) != 2 || string(got[0].Before) != `{"status":"banned"}` || string(got[0].After) != `{"status":"active"}` {
		t.Fatalf("recovered unban: %+v", got)
	}
}
