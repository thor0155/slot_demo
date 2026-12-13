package upstream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

func serve(t *testing.T, status int, body string) (*Client, *http.Request) {
	t.Helper()
	got := new(http.Request)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = *r.Clone(context.Background())
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewClient("svc", srv.URL+"/", "tok", srv.Client()), got
}

func TestListAnswer(t *testing.T) {
	c, got := serve(t, 200, `{"data":[{"id":"7"}],"page":{"page":2,"size":5,"total":11}}`)
	var out []struct{ ID string }
	p, err := c.Get(context.Background(), "/internal/v1/users", url.Values{"page": {"2"}}, &out)
	require.NoError(t, err)
	assert.Equal(t, &Page{Page: 2, Size: 5, Total: 11}, p)
	assert.Equal(t, "7", out[0].ID)
	assert.Equal(t, "tok", got.Header.Get(httpx.InternalTokenHeader))
	assert.Equal(t, "/internal/v1/users?page=2", got.URL.RequestURI())
}

func TestRefusalsPassedOn(t *testing.T) {
	for code, status := range map[string]int{"NotFound": 404, "Conflict": 409, "InvalidRequest": 400,
		"TooManyRequests": 429, "InsufficientBalance": 409} {
		c, _ := serve(t, status, `{"error":{"code":"`+code+`","message":"no such thing"}}`)
		_, err := c.Get(context.Background(), "/x", nil, nil)
		assert.Equal(t, code, errorx.GetCode(err), code)
		assert.EqualError(t, err, "no such thing")
		assert.True(t, Refused(err))
	}
}

// A refusal of admin's own call (a wrong internal token) must not reach the
// admin web as a 401 or 403, which would read as the admin's own session.
func TestOwnFaultsAreInternal(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{
		{403, `{"error":{"code":"Forbidden","message":"bad token"}}`},
		{403, `{"error":{"code":"AccountBanned","message":"banned"}}`},
		{404, `not json`},
		{401, `{"error":{"code":"Unauthorized","message":"no"}}`},
		{502, `bad gateway`},
		{500, `{"error":{"code":"Failure","message":"internal error"}}`},
	} {
		c, _ := serve(t, tc.status, tc.body)
		_, err := c.Do(context.Background(), http.MethodPost, "/x", map[string]int{"a": 1}, nil)
		require.Error(t, err)
		assert.Equal(t, errorx.ErrorCodeFailure, errorx.GetCode(err), tc.status)
		assert.False(t, Refused(err))
	}
}
