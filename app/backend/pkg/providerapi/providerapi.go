// Package providerapi is the contract between platform and the game
// providers that bring games to it (docs/13-provider-integration.md): where
// the provider API lives and how each request to it is signed.
//
// Every request carries the provider's code, the time and an HMAC-SHA256
// signature over both and over the request itself, made with the secret the
// platform gave the provider:
//
//	X-Provider:  slotdemo
//	X-Timestamp: 1765584000                       (Unix seconds)
//	X-Signature: hex(HMAC-SHA256(secret, provider "\n" timestamp "\n" method "\n" path "\n" hex(SHA-256(body))))
//
// The path includes the query string, as sent. The secret is used as given
// (its text, not decoded). Platform refuses a timestamp more than MaxSkew away
// from its clock. Within that window a captured request can be replayed, which
// changes nothing: every money call is idempotent on its round or tx ID.
//
// Platform signs the callbacks it sends a provider (BalanceChanged) the same
// way, with that provider's code and secret, so the provider checks them with
// Verify.
package providerapi

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// PathPrefix is where platform serves the provider API.
const PathPrefix = "/api/platform/v1/provider"

// Request headers.
const (
	HeaderProvider  = "X-Provider"
	HeaderTimestamp = "X-Timestamp"
	HeaderSignature = "X-Signature"
)

// MaxSkew is how far a request's timestamp may be from platform's clock.
const MaxSkew = 5 * time.Minute

// MaxBody caps the request body platform reads to check a signature.
const MaxBody = 1 << 20

// Sign returns the signature of a request.
func Sign(secret, provider, timestamp, method, path string, body []byte) string {
	sum := sha256.Sum256(body)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strings.Join([]string{provider, timestamp, method, path, hex.EncodeToString(sum[:])}, "\n")))
	return hex.EncodeToString(mac.Sum(nil))
}

// Verify reports whether signature signs the request, and whether timestamp
// is within MaxSkew of now.
func Verify(secret, provider, timestamp, method, path string, body []byte, signature string, now time.Time) bool {
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return false
	}
	if d := now.Sub(time.Unix(ts, 0)); d > MaxSkew || d < -MaxSkew {
		return false
	}
	want := Sign(secret, provider, timestamp, method, path, body)
	return hmac.Equal([]byte(want), []byte(strings.ToLower(signature)))
}

// Transport signs every request it sends for the provider. Use it as the
// transport of the http.Client that calls the provider API.
type Transport struct {
	Provider string
	Secret   string
	Base     http.RoundTripper // nil: http.DefaultTransport
	Now      func() time.Time  // nil: time.Now
}

func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		b, err := io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil {
			return nil, err
		}
		body = b
	}
	now := time.Now
	if t.Now != nil {
		now = t.Now
	}
	ts := strconv.FormatInt(now().Unix(), 10)
	r := req.Clone(req.Context())
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	r.Header.Set(HeaderProvider, t.Provider)
	r.Header.Set(HeaderTimestamp, ts)
	r.Header.Set(HeaderSignature, Sign(t.Secret, t.Provider, ts, r.Method, r.URL.RequestURI(), body))
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(r)
}
