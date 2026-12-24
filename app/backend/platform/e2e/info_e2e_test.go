//go:build e2e

package e2e

import (
	"testing"

	"slotdemo/pkg/e2ekit"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type gameInfo struct {
	RTPBP       int               `json:"rtp_bp"`
	Volatility  string            `json:"volatility"`
	MaxWinX     int               `json:"max_win_x"`
	Description map[string]string `json:"description"`
}

func info() map[string]any {
	return map[string]any{"rtp_bp": 9612, "volatility": "medium", "max_win_x": 2500,
		"description": map[string]string{"en": "An E2E slot.", "zh-TW": "E2E 老虎機。"}}
}

func lobbyInfo(t *testing.T, pl e2ekit.Player, code string) *gameInfo {
	t.Helper()
	r := e2ekit.Call(t, "GET", e2ekit.PlatformURL+"/api/platform/v1/lobby", nil, e2ekit.Bearer(pl.Access))
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var l struct {
		Games []struct {
			Code string    `json:"code"`
			Info *gameInfo `json:"info"`
		} `json:"games"`
	}
	r.Into(t, &l)
	for _, g := range l.Games {
		if g.Code == code {
			return g.Info
		}
	}
	t.Fatalf("game %s not in the lobby", code)
	return nil
}

// A provider gives its game's info; the lobby shows it with the game.
func TestGameInfo(t *testing.T) {
	p := e2ekit.NewProvider(t)
	game := p.AddGame(t, "https://example.test/play")
	pl := e2ekit.NewPlayer(t, "info")
	require.Nil(t, lobbyInfo(t, pl, game), "info before the provider gives it")

	r := p.Call(t, "PUT", "/games/"+game+"/info", info())
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	var v struct {
		Info *gameInfo `json:"info"`
	}
	r.Into(t, &v)
	want := &gameInfo{RTPBP: 9612, Volatility: "medium", MaxWinX: 2500,
		Description: map[string]string{"en": "An E2E slot.", "zh-TW": "E2E 老虎機。"}}
	assert.Equal(t, want, v.Info, "the provider's answer")
	assert.Equal(t, want, lobbyInfo(t, pl, game), "the lobby")

	// renaming the game (the provider's PUT /games/:code) keeps its info
	r = p.Call(t, "PUT", "/games/"+game, map[string]any{"name": "E2E Game 2", "launch_url": "https://example.test/play"})
	require.Equal(t, 200, r.Status, "%s", r.Raw)
	assert.Equal(t, want, lobbyInfo(t, pl, game), "after a rename")
}

// Info out of range, or for another provider's game, is refused.
func TestGameInfoRefusals(t *testing.T) {
	p := e2ekit.NewProvider(t)
	game := p.AddGame(t, "https://example.test/play")
	for name, change := range map[string]func(map[string]any){
		"rtp over 100%":      func(m map[string]any) { m["rtp_bp"] = 10001 },
		"unknown volatility": func(m map[string]any) { m["volatility"] = "extreme" },
		"no max win":         func(m map[string]any) { delete(m, "max_win_x") },
		"no en description":  func(m map[string]any) { m["description"] = map[string]string{"zh-TW": "只有中文"} },
		"unknown language":   func(m map[string]any) { m["description"] = map[string]string{"en": "x", "fr": "y"} },
	} {
		t.Run(name, func(t *testing.T) {
			body := info()
			change(body)
			r := p.Call(t, "PUT", "/games/"+game+"/info", body)
			require.Equal(t, 400, r.Status, "%s", r.Raw)
		})
	}
	other := e2ekit.NewProvider(t)
	r := other.Call(t, "PUT", "/games/"+game+"/info", info())
	require.Equal(t, 404, r.Status, "another provider's game: %s", r.Raw)
}

// Platform can set a game's info too, through the internal API, and an
// admin's PutGame keeps it.
func TestGameInfoInternal(t *testing.T) {
	p := e2ekit.NewProvider(t)
	game := p.AddGame(t, "https://example.test/play")
	g := games(t)
	in := &platformv1.GameInfo{RtpBp: 9550, Volatility: "very_high", MaxWinX: 10000,
		Description: map[string]string{"en": "Set by platform."}}
	set, err := g.SetGameInfo(ctx, &platformv1.SetGameInfoRequest{Code: game, Info: in})
	require.NoError(t, err)
	require.EqualValues(t, 9550, set.GetGame().GetInfo().GetRtpBp())

	_, err = g.PutGame(ctx, &platformv1.PutGameRequest{Code: game, Provider: p.Code, Name: "Renamed",
		Status: platformv1.GameStatus_GAME_STATUS_ACTIVE, Sort: 99, LaunchUrl: "https://example.test/play"})
	require.NoError(t, err)
	list, err := g.ListGames(ctx, &platformv1.ListGamesRequest{})
	require.NoError(t, err)
	for _, x := range list.GetGames() {
		if x.GetCode() == game {
			assert.Equal(t, "very_high", x.GetInfo().GetVolatility(), "after PutGame")
			return
		}
	}
	t.Fatalf("game %s not listed", game)
}
