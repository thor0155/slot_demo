package platformclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"slotdemo/payment/internal/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

	require.NoError(t, newClient(srv.URL, time.Second).Deposit(context.Background(), 42, "17", 550000, "pack_500"))
	assert.Equal(t, "/internal/v1/wallets/42/deposit", got.path)
	assert.Equal(t, "s3cret", got.token)
	assert.Equal(t, depositReq{OrderID: "17", Amount: 550000, Remark: "pack_500"}, got.body)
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
	assert.ErrorContains(t, err, "platform deposit: refused: 409 Conflict")
}

func TestDepositsPages(t *testing.T) {
	var afters []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		assert.Equal(t, "/internal/v1/reports/deposits", r.URL.Path)
		assert.Equal(t, "2026-12-09", q.Get("from"))
		assert.Equal(t, "2026-12-11", q.Get("to"))
		assert.Equal(t, "1000", q.Get("limit"))
		assert.Equal(t, "s3cret", r.Header.Get(httpx.InternalTokenHeader))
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
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "1", got[0].OrderID)
	assert.EqualValues(t, 200, got[1].Amount)
	assert.Equal(t, []string{"", "7"}, afters)
}
