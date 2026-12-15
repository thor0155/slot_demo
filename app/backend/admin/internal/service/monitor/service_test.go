package monitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"slotdemo/admin/internal/service/upstream"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

// A slow auth gives up within the lookup's own deadline, and its failure is
// kept for a while: the next events do not ask it again.
func TestNicknameGivesUpOnASlowAuth(t *testing.T) {
	var calls atomic.Int32
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer slow.Close()
	s := NewService(nil, &upstream.Services{Auth: upstream.NewClient("auth", slow.URL, "t", slow.Client())}, zap.NewNop())

	for i := 0; i < 3; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		start := time.Now()
		assert.Empty(t, s.Nickname(ctx, "7"))
		cancel()
		assert.Less(t, time.Since(start), time.Second, "gives up within the deadline")
	}
	assert.EqualValues(t, 1, calls.Load(), "the failure is kept: auth is asked once")
}

func TestNicknameIsKept(t *testing.T) {
	var calls atomic.Int32
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"7","nickname":"Ace"}]}`))
	}))
	defer auth.Close()
	s := NewService(nil, &upstream.Services{Auth: upstream.NewClient("auth", auth.URL, "t", auth.Client())}, zap.NewNop())
	for i := 0; i < 2; i++ {
		assert.Equal(t, "Ace", s.Nickname(context.Background(), "7"))
	}
	assert.EqualValues(t, 1, calls.Load(), "the nickname is kept: auth is asked once")
}
