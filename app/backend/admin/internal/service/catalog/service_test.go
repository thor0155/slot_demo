package catalog

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestMayBeLostCreate(t *testing.T) {
	now := time.Now()
	in := GameInput{Provider: "p", Name: "N", Status: "hidden", Sort: 3, LaunchURL: "http://x/"}
	game := func(made time.Time) *Game {
		return &Game{Code: "c", Provider: "p", Name: "N", Status: "hidden", Sort: 3, LaunchURL: "http://x/", CreatedAt: made}
	}
	assert.True(t, mayBeLostCreate(game(now.Add(-time.Minute)), in, now),
		"a game just made with the same fields is taken for the earlier attempt")
	assert.False(t, mayBeLostCreate(game(now.Add(-lostCreateWindow-time.Second)), in, now),
		"a game made long ago (seeded, say) is not claimed")
	other := in
	other.Name = "Other"
	assert.False(t, mayBeLostCreate(game(now), other, now), "other fields: the code is taken")
}
