package catalog

import (
	"testing"
	"time"
)

func TestMayBeLostCreate(t *testing.T) {
	now := time.Now()
	in := GameInput{Provider: "p", Name: "N", Status: "hidden", Sort: 3, LaunchURL: "http://x/"}
	game := func(made time.Time) *Game {
		return &Game{Code: "c", Provider: "p", Name: "N", Status: "hidden", Sort: 3, LaunchURL: "http://x/", CreatedAt: made}
	}
	if !mayBeLostCreate(game(now.Add(-time.Minute)), in, now) {
		t.Fatal("a game just made with the same fields should be taken for the earlier attempt")
	}
	if mayBeLostCreate(game(now.Add(-lostCreateWindow-time.Second)), in, now) {
		t.Fatal("a game made long ago (seeded, say) must not be claimed")
	}
	other := in
	other.Name = "Other"
	if mayBeLostCreate(game(now), other, now) {
		t.Fatal("other fields: the code is taken")
	}
}
