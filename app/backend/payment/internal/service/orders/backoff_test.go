package orders

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestBackoff(t *testing.T) {
	for n, want := range map[int]time.Duration{
		-1: time.Second, 0: time.Second, 1: time.Second, 2: 2 * time.Second, 3: 4 * time.Second,
		9: 256 * time.Second, 10: maxBackoff, 30: maxBackoff, 1000: maxBackoff,
	} {
		assert.Equal(t, want, Backoff(n), "Backoff(%d)", n)
	}
}
