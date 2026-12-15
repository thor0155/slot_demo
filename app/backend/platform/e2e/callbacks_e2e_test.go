//go:build e2e

package e2e

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"slotdemo/pkg/e2ekit"
	"slotdemo/pkg/providerapi"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// receiver is a provider's callback endpoint, served by the test on the
// host; platform, in Docker, reaches it at E2E_CALLBACK_HOST
// (host.docker.internal unless set).
type receiver struct {
	url   string
	got   chan providerapi.BalanceChanged
	fails atomic.Int32 // answer 500 to this many callbacks first
}

func newReceiver(t *testing.T, p e2ekit.Provider) *receiver {
	t.Helper()
	ln, err := net.Listen("tcp", "0.0.0.0:0")
	require.NoError(t, err)
	rc := &receiver{got: make(chan providerapi.BalanceChanged, 16)}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get(providerapi.HeaderProvider) != p.Code || !providerapi.Verify(p.Secret, p.Code,
			r.Header.Get(providerapi.HeaderTimestamp), r.Method, r.URL.RequestURI(), body,
			r.Header.Get(providerapi.HeaderSignature), time.Now()) {
			t.Errorf("callback not signed by platform for %s: %s", p.Code, r.Header)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var e providerapi.BalanceChanged
		assert.NoError(t, json.Unmarshal(body, &e), "callback body")
		rc.got <- e
		if rc.fails.Add(-1) >= 0 {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	host := os.Getenv("E2E_CALLBACK_HOST")
	if host == "" {
		host = "host.docker.internal"
	}
	rc.url = "http://" + host + ":" + strconv.Itoa(ln.Addr().(*net.TCPAddr).Port) + "/cb?p=" + p.Code
	return rc
}

func (rc *receiver) next(t *testing.T, within time.Duration) providerapi.BalanceChanged {
	t.Helper()
	select {
	case e := <-rc.got:
		return e
	case <-time.After(within):
		t.Fatalf("no callback within %s", within)
		return providerapi.BalanceChanged{}
	}
}

func (rc *receiver) none(t *testing.T, within time.Duration) {
	t.Helper()
	select {
	case e := <-rc.got:
		t.Fatalf("unexpected callback %+v", e)
	case <-time.After(within):
	}
}

func setCallbackURL(t *testing.T, p e2ekit.Provider, url string) e2ekit.Resp {
	t.Helper()
	return e2ekit.Call(t, "PUT", e2ekit.PlatformURL+"/internal/v1/providers/"+p.Code,
		map[string]any{"name": "E2E Provider", "status": "active", "callback_url": url}, e2ekit.Internal(t))
}

func adjust(t *testing.T, p e2ekit.Player, amount int64) {
	t.Helper()
	body := map[string]any{"kind": "correction", "amount": amount, "reason": "e2e", "operator": "e2e-admin",
		"idempotency_key": "e2e-cb-" + strconv.FormatInt(time.Now().UnixNano(), 10)}
	resp := e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/internal/v1/wallets/"+p.ID+"/adjust", body,
		e2ekit.Internal(t))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
}

// A provider hears of the balance changes of its players made outside the
// rounds, signed with its secret, until it answers 2xx.
func TestProviderCallbacks(t *testing.T) {
	s := newStage(t)
	rc := newReceiver(t, s.prov)
	resp := setCallbackURL(t, s.prov, "ftp://example.com/cb")
	require.Equal(t, 400, resp.Status, "%s", resp.Raw)
	resp = setCallbackURL(t, s.prov, rc.url)
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	p := s.player(t)

	// the wallet is made on first use: its signup bonus is a change too
	e2ekit.Balance(t, p)
	e := rc.next(t, 10*time.Second)
	require.Equal(t, "signup_bonus", e.Type, "signup callback")
	require.EqualValues(t, signupBonus, e.BalanceAfter, "signup callback")

	// a refused callback is sent again (after 5s)
	rc.fails.Store(1)
	adjust(t, p, 500*credit)
	first := rc.next(t, 10*time.Second)
	again := rc.next(t, 15*time.Second)
	require.EqualValues(t, again, first, "callbacks")
	require.EqualValues(t, providerapi.EventBalanceChanged, again.Event, "callbacks")
	require.EqualValues(t, p.ID, again.UserID, "callbacks")
	require.Equal(t, "admin_adjust", again.Type, "callbacks")
	require.EqualValues(t, 500*credit, again.Amount, "callbacks")
	require.EqualValues(t, signupBonus+500*credit, again.BalanceAfter, "callbacks")
	// the receiver answers after handing the callback over: wait for the mark
	var list []struct {
		ID       string `json:"id"`
		LedgerID string `json:"ledger_id"`
		Status   string `json:"status"`
		Attempts int    `json:"attempts"`
	}
	var r e2ekit.Resp
	for deadline := time.Now().Add(5 * time.Second); ; {
		r = e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/internal/v1/providers/"+s.prov.Code+"/callbacks", nil, e2ekit.Internal(t))
		require.Equal(t, 200, r.Status, "%s", r.Raw)
		r.Into(t, &list)
		if len(list) > 0 && list[0].Status == "delivered" || time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	require.Len(t, list, 2, "callbacks: %s", r.Raw)
	require.EqualValues(t, again.LedgerID, list[0].LedgerID, "callbacks: %s", r.Raw)
	require.Equal(t, "delivered", list[0].Status, "callbacks: %s", r.Raw)
	require.EqualValues(t, 2, list[0].Attempts, "callbacks: %s", r.Raw)
	// only failed callbacks are sent again by hand
	resp = e2ekit.Call(t, "POST", e2ekit.PlatformURL+"/internal/v1/providers/"+s.prov.Code+"/callbacks/"+
		list[0].ID+"/resend", nil, e2ekit.Internal(t))
	require.Equal(t, 404, resp.Status, "%s", resp.Raw)
	require.Equal(t, "NotFound", resp.Error.Code)

	// a round's entries get none: the provider has its own call's answer
	resp = s.settle(t, s.settleBody(p, roundID(), 100*credit, 0))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	// nor does a player who never opened the provider's games
	adjust(t, e2ekit.NewPlayer(t, "platform"), 100*credit)
	rc.none(t, 3*time.Second)

	// nor a suspended provider's players
	resp = e2ekit.Call(t, "PUT", e2ekit.PlatformURL+"/internal/v1/providers/"+s.prov.Code,
		map[string]any{"name": "E2E Provider", "status": "suspended", "callback_url": rc.url}, e2ekit.Internal(t))
	require.Equal(t, 200, resp.Status, "%s", resp.Raw)
	adjust(t, p, 100*credit)
	rc.none(t, 3*time.Second)
}
