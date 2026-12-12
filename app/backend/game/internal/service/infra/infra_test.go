package infra

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"slotdemo/pkg/platform"

	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/errorx"
)

type versions map[string]uint32

func (v versions) GetVersion(_ context.Context, s string) (uint32, bool, error) {
	n, ok := v[s]
	return n, ok, nil
}
func (v versions) SetVersion(_ context.Context, s string, n uint32) error { v[s] = n; return nil }

func keys(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func TestTokenVerifier(t *testing.T) {
	store := versions{"7": 3}
	gamePub, gamePriv := keys(t)
	authPub, authPriv := keys(t)
	_, adminPriv := keys(t)
	v := NewTokenVerifier(
		authx.NewVerifier(gamePub, "slotdemo-game", platform.AudienceGameSession, store),
		authx.NewVerifier(authPub, "slotdemo-auth", platform.AudiencePlayer, store),
	)
	issue := func(key ed25519.PrivateKey, iss, aud string, ttl time.Duration, tv uint32) string {
		tok, _, err := authx.NewIssuer(key, iss, aud, ttl).Issue("7", tv)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	ctx := context.Background()

	for name, tok := range map[string]string{
		"game session": issue(gamePriv, "slotdemo-game", platform.AudienceGameSession, time.Hour, 3),
		"auth player":  issue(authPriv, "slotdemo-auth", platform.AudiencePlayer, time.Hour, 3),
	} {
		c, err := v.Verify(ctx, tok)
		if err != nil || c.Subject != "7" || c.TokenVersion != 3 {
			t.Fatalf("%s: %v %+v", name, err, c)
		}
	}

	for name, c := range map[string]struct {
		tok  string
		code errorx.ErrorCode
	}{
		"revoked session":       {issue(gamePriv, "slotdemo-game", platform.AudienceGameSession, time.Hour, 2), errorx.ErrorCodeInvalidToken},
		"expired session":       {issue(gamePriv, "slotdemo-game", platform.AudienceGameSession, -time.Minute, 3), errorx.ErrorCodeTokenExpired},
		"expired player":        {issue(authPriv, "slotdemo-auth", platform.AudiencePlayer, -time.Minute, 3), errorx.ErrorCodeTokenExpired},
		"admin token":           {issue(adminPriv, "slotdemo-auth", platform.AudienceAdmin, time.Hour, 3), errorx.ErrorCodeInvalidToken},
		"session with auth key": {issue(authPriv, "slotdemo-game", platform.AudienceGameSession, time.Hour, 3), errorx.ErrorCodeInvalidToken},
		"player with game key":  {issue(gamePriv, "slotdemo-auth", platform.AudiencePlayer, time.Hour, 3), errorx.ErrorCodeInvalidToken},
		"garbage":               {"not-a-token", errorx.ErrorCodeInvalidToken},
	} {
		if _, err := v.Verify(ctx, c.tok); errorx.GetCode(err) != c.code {
			t.Errorf("%s: want %s, got %v", name, c.code, err)
		}
	}
}
