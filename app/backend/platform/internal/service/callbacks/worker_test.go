package callbacks

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"slotdemo/pkg/providerapi"
	"slotdemo/platform/internal/config"
	"slotdemo/platform/internal/model/entity"
)

func TestBackoff(t *testing.T) {
	for attempts, want := range map[int]time.Duration{
		1: 5 * time.Second, 2: 10 * time.Second, 3: 20 * time.Second, 8: 10 * time.Minute, 50: 10 * time.Minute,
	} {
		if got := Backoff(attempts); got != want {
			t.Errorf("Backoff(%d) = %v, want %v", attempts, got, want)
		}
	}
}

const secret = "0123456789abcdef0123456789abcdef"

func TestPostSigns(t *testing.T) {
	var verified bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		verified = r.Header.Get(providerapi.HeaderProvider) == "acme" && providerapi.Verify(secret, "acme",
			r.Header.Get(providerapi.HeaderTimestamp), r.Method, r.URL.RequestURI(), body,
			r.Header.Get(providerapi.HeaderSignature), time.Now())
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "/cb", http.StatusFound)
		}
	}))
	defer srv.Close()
	w := &Worker{cfg: &config.Config{CallbackTimeout: time.Second}, base: http.DefaultTransport}
	c := &entity.ProviderCallback{ProviderCode: "acme", Payload: []byte(`{"ledger_id":"1"}`)}

	if err := w.post(context.Background(), c, &target{url: srv.URL + "/cb?x=1", secret: secret}); err != nil || !verified {
		t.Fatalf("post: %v, verified %v", err, verified)
	}
	// a redirect is not followed: it would be signed for another path
	err := w.post(context.Background(), c, &target{url: srv.URL + "/moved", secret: secret})
	if err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("redirect: %v", err)
	}
	if err := w.post(context.Background(), c, &target{url: srv.URL + "/cb", secret: "wrong" + secret}); err != nil || verified {
		t.Fatalf("wrong secret still verified: %v", err)
	}
}
