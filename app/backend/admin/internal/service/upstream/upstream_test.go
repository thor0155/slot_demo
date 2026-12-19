package upstream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/errorx"
)

func serve(t *testing.T, status int, contentType, body string) (*Client, *http.Request) {
	t.Helper()
	got := new(http.Request)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = *r.Clone(context.Background())
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Set-Cookie", "x=y")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewClient("svc", srv.URL+"/", srv.Client()), got
}

// An icon is passed through with the headers it keeps, and the request
// carries the given headers but no internal token: the API is public.
func TestGetRaw(t *testing.T) {
	c, got := serve(t, 200, "image/png", "PNG")
	raw, err := c.GetRaw(context.Background(), "/api/platform/v1/games/x/icon?v=1", http.Header{"If-None-Match": {`"v0"`}})
	require.NoError(t, err)
	assert.Equal(t, 200, raw.Status)
	assert.Equal(t, []byte("PNG"), raw.Body)
	assert.Equal(t, "image/png", raw.Header.Get("Content-Type"))
	assert.Equal(t, `"v1"`, raw.Header.Get("ETag"))
	assert.Empty(t, raw.Header.Get("Set-Cookie"))
	assert.Equal(t, "/api/platform/v1/games/x/icon?v=1", got.URL.RequestURI())
	assert.Equal(t, `"v0"`, got.Header.Get("If-None-Match"))
	assert.Empty(t, got.Header.Get("X-Internal-Token"))

	c, _ = serve(t, 304, "image/png", "")
	raw, err = c.GetRaw(context.Background(), "/x", nil)
	require.NoError(t, err)
	assert.Equal(t, 304, raw.Status)
}

func TestRefusalsPassedOn(t *testing.T) {
	for code, status := range map[string]int{"NotFound": 404, "InvalidRequest": 400, "TooManyRequests": 429} {
		c, _ := serve(t, status, "application/json", `{"error":{"code":"`+code+`","message":"no such thing"}}`)
		_, err := c.GetRaw(context.Background(), "/x", nil)
		assert.Equal(t, code, errorx.GetCode(err), code)
		assert.EqualError(t, err, "no such thing")
		assert.True(t, Refused(err))
	}
}

// Any other answer is our fault and must not reach the admin web as a 401 or
// 403, which would read as the admin's own session.
func TestOwnFaultsAreInternal(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{
		{403, `{"error":{"code":"Forbidden","message":"no"}}`},
		{401, `{"error":{"code":"Unauthorized","message":"no"}}`},
		{404, `not json`},
		{502, `bad gateway`},
		{500, `{"error":{"code":"Failure","message":"internal error"}}`},
	} {
		c, _ := serve(t, tc.status, "application/json", tc.body)
		_, err := c.GetRaw(context.Background(), "/x", nil)
		require.Error(t, err)
		assert.Equal(t, errorx.ErrorCodeFailure, errorx.GetCode(err), tc.status)
		assert.False(t, Refused(err))
	}
}
