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

func TestDepositErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/internal/v1/wallets/1/deposit":
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":{"code":"Conflict","message":"order already credited with another player or amount"}}`))
		case "/internal/v1/wallets/2/deposit":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("upstream down"))
		default:
			time.Sleep(200 * time.Millisecond)
		}
	}))
	defer srv.Close()
	c := newClient(srv.URL, 50*time.Millisecond)

	err := c.Deposit(context.Background(), 1, "17", 1, "")
	if err == nil || !strings.Contains(err.Error(), "409 Conflict") {
		t.Fatalf("conflict: %v", err)
	}
	err = c.Deposit(context.Background(), 2, "17", 1, "")
	if err == nil || !strings.Contains(err.Error(), "502 upstream down") {
		t.Fatalf("non-JSON error: %v", err)
	}
	if err = c.Deposit(context.Background(), 3, "17", 1, ""); err == nil {
		t.Fatal("want a timeout error")
	}
	srv.Close()
	if err = c.Deposit(context.Background(), 1, "17", 1, ""); err == nil {
		t.Fatal("want a connection error")
	}
}
