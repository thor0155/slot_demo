// Package platform holds the conventions every slot_demo service shares.
package platform

// Token audiences keep player and admin tokens apart: each authx.Verifier
// accepts exactly one.
const (
	AudiencePlayer = "player"
	AudienceAdmin  = "admin"
)
