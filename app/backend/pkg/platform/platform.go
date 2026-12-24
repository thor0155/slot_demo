// Package platform holds the conventions every slot_demo service shares.
package platform

// Token audiences keep player and admin tokens apart: each authx.Verifier
// accepts exactly one. Game sessions are issued by game itself after a launch
// (docs/11-platform-web.md), with their own key and audience.
const (
	AudiencePlayer      = "player"
	AudienceAdmin       = "admin"
	AudienceGameSession = "game-session"
	// AudienceGameDemo: game's demo play sessions, which have no player.
	AudienceGameDemo = "game-demo"
)
