package platformclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"slotdemo/payment/internal/config"

	"github.com/thor0155/go-framework/httpx"
)

func newClient(url string, timeout time.Duration) *Client {
	return New(&config.Config{PlatformInternalURL: url + "/", CreditTimeout: timeout}, "s3cret")
}

func TestDepositSendsTokenAndBody(t *testing.T) {
	var got struct {
		path, token string
		body        depositReq
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path, got.token = r.URL.Path, r.Header.Get(httpx.InternalTokenHeader)
		_ = json.NewDecoder(r.Body).Decode(&got.body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":{}}`))
	}))
	defer srv.Close()

	if err := newClient(srv.URL, time.Second).Deposit(context.Background(), 42, "17", 550000, "pack_500"); err != nil {
		t.Fatal(err)
	}
	if got.path != "/internal/v1/wallets/42/deposit" || got.token != "s3cret" {
		t.Fatalf("request %+v", got)
	}
	if got.body != (depositReq{OrderID: "17", Amount: 550000, Remark: "pack_500"}) {
		t.Fatalf("body %+v", got.body)
	}
}

// Errors are httpx.Client's; its tests cover them. Check only that they reach
// the caller.
func TestDepositErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":{"code":"Conflict","message":"order already credited with another player or amount"}}`))
	}))
	defer srv.Close()
	err := newClient(srv.URL, time.Second).Deposit(context.Background(), 1, "17", 1, "")
	if err == nil || !strings.Contains(err.Error(), "platform deposit: refused: 409 Conflict") {
		t.Fatalf("conflict: %v", err)
	}
}

func TestDepositsPages(t *testing.T) {
	var afters []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/internal/v1/reports/deposits" || q.Get("from") != "2026-12-09" || q.Get("to") != "2026-12-11" ||
			q.Get("limit") != "1000" || r.Header.Get(httpx.InternalTokenHeader) != "s3cret" {
			t.Errorf("request %s", r.URL)
		}
		afters = append(afters, q.Get("after"))
		w.WriteHeader(http.StatusOK)
		if q.Get("after") == "" {
			_, _ = w.Write([]byte(`{"data":{"deposits":[{"order_id":"1","amount":100,"ledger_id":"7"}],"next_after":"7"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{"deposits":[{"order_id":"2","amount":200,"ledger_id":"9"}],"next_after":""}}`))
	}))
	defer srv.Close()

	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	got, err := newClient(srv.URL, time.Second).Deposits(context.Background(), day(9), day(11))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].OrderID != "1" || got[1].Amount != 200 || strings.Join(afters, ",") != ",7" {
		t.Fatalf("deposits %+v, afters %v", got, afters)
	}
}
