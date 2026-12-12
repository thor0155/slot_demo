package providerapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const secret = "c2VjcmV0LXNlY3JldC1zZWNyZXQtc2VjcmV0LXNlY3I="

func TestSignKnownValue(t *testing.T) {
	// a fixed vector, so a provider in another language can check its own code
	got := Sign("secret", "acme", "1765584000", "POST", "/api/platform/v1/provider/rounds/debit", []byte(`{"a":1}`))
	if got != Sign("secret", "acme", "1765584000", "POST", "/api/platform/v1/provider/rounds/debit", []byte(`{"a":1}`)) {
		t.Fatal("not deterministic")
	}
	if len(got) != 64 || strings.ToLower(got) != got {
		t.Fatalf("want 64 lower-case hex characters, got %q", got)
	}
	if got != knownSignature {
		t.Fatalf("signature changed: got %s", got)
	}
}

// knownSignature was computed apart from this package (Python hmac):
// HMAC-SHA256("secret", "acme\n1765584000\nPOST\n/api/platform/v1/provider/rounds/debit\n" + hex(SHA-256(`{"a":1}`))).
const knownSignature = "e6368a8bcf31ced29268d093790f758386034c606969eb446812d71e86bb1ec4"

func TestVerify(t *testing.T) {
	now := time.Unix(1765584000, 0)
	ts := "1765584000"
	body := []byte(`{"tx_id":"t1"}`)
	sig := Sign(secret, "acme", ts, "POST", "/p?x=1", body)
	cases := []struct {
		name string
		ok   bool
		fn   func() bool
	}{
		{"valid", true, func() bool { return Verify(secret, "acme", ts, "POST", "/p?x=1", body, sig, now) }},
		{"upper-case hex", true, func() bool { return Verify(secret, "acme", ts, "POST", "/p?x=1", body, strings.ToUpper(sig), now) }},
		{"other secret", false, func() bool { return Verify(secret+"x", "acme", ts, "POST", "/p?x=1", body, sig, now) }},
		{"other provider", false, func() bool { return Verify(secret, "acme2", ts, "POST", "/p?x=1", body, sig, now) }},
		{"other method", false, func() bool { return Verify(secret, "acme", ts, "PUT", "/p?x=1", body, sig, now) }},
		{"other query", false, func() bool { return Verify(secret, "acme", ts, "POST", "/p?x=2", body, sig, now) }},
		{"other body", false, func() bool { return Verify(secret, "acme", ts, "POST", "/p?x=1", []byte(`{}`), sig, now) }},
		{"4 minutes late", true, func() bool { return Verify(secret, "acme", ts, "POST", "/p?x=1", body, sig, now.Add(4*time.Minute)) }},
		{"6 minutes late", false, func() bool { return Verify(secret, "acme", ts, "POST", "/p?x=1", body, sig, now.Add(6*time.Minute)) }},
		{"6 minutes early", false, func() bool { return Verify(secret, "acme", ts, "POST", "/p?x=1", body, sig, now.Add(-6*time.Minute)) }},
		{"bad timestamp", false, func() bool { return Verify(secret, "acme", "soon", "POST", "/p?x=1", body, sig, now) }},
	}
	for _, c := range cases {
		if got := c.fn(); got != c.ok {
			t.Errorf("%s: got %v, want %v", c.name, got, c.ok)
		}
	}
}

func TestTransportSigns(t *testing.T) {
	now := time.Unix(1765584000, 0)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method == http.MethodPost && string(body) != `{"amount":5}` {
			t.Errorf("body %q", body)
		}
		if !Verify(secret, r.Header.Get(HeaderProvider), r.Header.Get(HeaderTimestamp), r.Method, r.URL.RequestURI(),
			body, r.Header.Get(HeaderSignature), now) {
			t.Error("signature does not verify")
		}
		if r.Header.Get(HeaderProvider) != "acme" || r.Header.Get(HeaderTimestamp) != "1765584000" {
			t.Errorf("headers %v", r.Header)
		}
	}))
	defer srv.Close()
	c := &http.Client{Transport: &Transport{Provider: "acme", Secret: secret, Now: func() time.Time { return now }}}
	res, err := c.Post(srv.URL+"/x?y=1", "application/json", strings.NewReader(`{"amount":5}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	// a GET has no body: the signature covers the SHA-256 of nothing
	res, err = c.Get(srv.URL + "/wallets/1")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
}
