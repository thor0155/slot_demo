package catalog

import (
	"encoding/json"
	"testing"
	"time"

	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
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

// Platform's games and announcements read as the admin web reads them: the
// status by name, admin's own icon path (null without an icon), unset
// times null.
func TestAsTheWebReadsThem(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	g := gameOf(&platformv1.Game{Code: "star slots", Provider: "acme", Name: "Star", Status: platformv1.GameStatus_GAME_STATUS_HIDDEN,
		Sort: 3, IconUrl: "/api/platform/v1/games/star%20slots/icon?v=abc", CreatedAt: timestamppb.New(at), UpdatedAt: timestamppb.New(at)})
	b, err := json.Marshal(g)
	require.NoError(t, err)
	assert.JSONEq(t, `{"code":"star slots","provider":"acme","name":"Star","status":"hidden","sort":3,"launch_url":"",
		"icon_url":"/api/admin/v1/games/star%20slots/icon?v=abc","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}`, string(b))
	assert.Nil(t, gameOf(&platformv1.Game{Code: "c"}).IconURL)

	a := announcementOf(&platformv1.Announcement{Id: 4, Text: "Hi", EndsAt: timestamppb.New(at), Operator: "admin:1"})
	assert.Equal(t, "4", a.ID)
	assert.Nil(t, a.StartsAt)
	require.NotNil(t, a.EndsAt)
	assert.True(t, a.EndsAt.Equal(at))
}
