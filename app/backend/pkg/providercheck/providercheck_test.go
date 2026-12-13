package providercheck

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"slotdemo/pkg/providerapi"
)

const secret = "0123456789abcdef0123456789abcdef"

func results(t *testing.T, cfg Config) map[string]Result {
	t.Helper()
	out := map[string]Result{}
	for _, r := range Run(context.Background(), cfg) {
		out[r.Name] = r
	}
	return out
}

func TestCallbackChecks(t *testing.T) {
	conformant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get(providerapi.HeaderProvider) != "acme" || !providerapi.Verify(secret, "acme",
			r.Header.Get(providerapi.HeaderTimestamp), r.Method, r.URL.RequestURI(), body,
			r.Header.Get(providerapi.HeaderSignature), time.Now()) {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer conformant.Close()
	careless := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer careless.Close()
	// a redirect to the conformant endpoint keeps the path, so a client that
	// followed it would pass; the platform does not follow it
	moved := httptest.NewServer(http.RedirectHandler(conformant.URL+"/cb", http.StatusPermanentRedirect))
	defer moved.Close()

	// the platform is unreachable: the credential fails, the rest still runs
	base := Config{PlatformURL: "http://127.0.0.1:1", Provider: "acme", Secret: secret}

	cfg := base
	cfg.CallbackURL = conformant.URL + "/cb?x=1"
	got := results(t, cfg)
	for _, name := range []string{"callback: signed", "callback: retried", "callback: bad signature",
		"callback: stale time", "callback: other provider"} {
		if got[name].Status != Pass {
			t.Errorf("conformant %s: %+v", name, got[name])
		}
	}
	if got["credential"].Status != Fail || got["money: redeem"].Status != Skip {
		t.Errorf("credential %+v, money %+v", got["credential"], got["money: redeem"])
	}

	cfg.CallbackURL = moved.URL + "/cb"
	if got = results(t, cfg); got["callback: signed"].Status != Fail || got["callback: retried"].Status != Fail {
		t.Errorf("redirecting receiver: %+v %+v", got["callback: signed"], got["callback: retried"])
	}

	cfg.CallbackURL = careless.URL
	got = results(t, cfg)
	if got["callback: signed"].Status != Pass || got["callback: bad signature"].Status != Fail ||
		got["callback: stale time"].Status != Fail || got["callback: other provider"].Status != Fail {
		t.Errorf("careless receiver: %+v", got)
	}
}
