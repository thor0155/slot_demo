package infra

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"slotdemo/game/internal/config"
	"slotdemo/pkg/platform"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
	require.NoError(t, err)
	return pub, priv
}

// The verifier takes game session tokens only: auth's player tokens, which
// the Cocos client used before phase 4.6.3, are refused.
func TestVerifier(t *testing.T) {
	store := versions{"7": 3}
	_, authPriv := keys(t)
	_, gamePriv := keys(t)
	cfg := &config.Config{SessionIssuer: "slotdemo-game"}
	v := ProvideVerifier(cfg, SessionKey(gamePriv), store)
	issue := func(key ed25519.PrivateKey, iss, aud string, ttl time.Duration, tv uint32) string {
		tok, _, err := authx.NewIssuer(key, iss, aud, ttl).Issue("7", tv)
		require.NoError(t, err)
		return tok
	}
	ctx := context.Background()

	c, err := v.Verify(ctx, issue(gamePriv, "slotdemo-game", platform.AudienceGameSession, time.Hour, 3))
	require.NoError(t, err)
	assert.Equal(t, "7", c.Subject)
	assert.EqualValues(t, 3, c.TokenVersion)

	for name, c := range map[string]struct {
		tok  string
		code errorx.ErrorCode
	}{
		"auth player token":     {issue(authPriv, "slotdemo-auth", platform.AudiencePlayer, time.Hour, 3), errorx.ErrorCodeInvalidToken},
		"player aud, game key":  {issue(gamePriv, "slotdemo-game", platform.AudiencePlayer, time.Hour, 3), errorx.ErrorCodeInvalidToken},
		"session with auth key": {issue(authPriv, "slotdemo-game", platform.AudienceGameSession, time.Hour, 3), errorx.ErrorCodeInvalidToken},
		"revoked session":       {issue(gamePriv, "slotdemo-game", platform.AudienceGameSession, time.Hour, 2), errorx.ErrorCodeInvalidToken},
		"expired session":       {issue(gamePriv, "slotdemo-game", platform.AudienceGameSession, -time.Minute, 3), errorx.ErrorCodeTokenExpired},
		"garbage":               {"not-a-token", errorx.ErrorCodeInvalidToken},
	} {
		_, err := v.Verify(ctx, c.tok)
		assert.Equal(t, c.code, errorx.GetCode(err), name)
	}
}
