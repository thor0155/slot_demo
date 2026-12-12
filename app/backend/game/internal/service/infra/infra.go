// Package infra builds the shared building blocks of the game service from
// its config: the token verifier, the game session issuer, the internal token
// and the rate limiter.
package infra

import (
	"context"
	"crypto/ed25519"

	"slotdemo/game/internal/config"
	"slotdemo/pkg/platform"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
	"github.com/thor0155/go-framework/security"
)

// RedisPrefix is the Redis key prefix of the game service.
const RedisPrefix = "game:"

// authVersionPrefix is where auth keeps each player's token version; the game
// service reads it to reject revoked tokens at once. Game session tokens carry
// the version of the player token that launched them, so they are checked
// against the same key.
const authVersionPrefix = "auth:tv:"

type InternalToken string

var ProvideSet = wire.NewSet(
	ProvideVersionStore,
	wire.Bind(new(authx.TokenVersionStore), new(*authx.RedisVersionStore)),
	ProvideSessionKey,
	ProvideSessionIssuer,
	ProvideTokenVerifier,
	ProvideInternalToken,
	ProvideRateLimiter,
)

func ProvideVersionStore(rdb db.RedisDB) *authx.RedisVersionStore {
	return authx.NewRedisVersionStore(rdb.Client, authVersionPrefix)
}

// SessionKey signs game session tokens.
type SessionKey ed25519.PrivateKey

func ProvideSessionKey(cfg *config.Config) (SessionKey, error) {
	key, err := authx.LoadPrivateKey(cfg.SessionKeyFile)
	return SessionKey(key), err
}

// SessionIssuer signs the game session tokens handed out after a launch.
type SessionIssuer struct{ *authx.Issuer }

func ProvideSessionIssuer(cfg *config.Config, key SessionKey) *SessionIssuer {
	return &SessionIssuer{authx.NewIssuer(ed25519.PrivateKey(key), cfg.SessionIssuer, platform.AudienceGameSession, cfg.SessionTTL)}
}

// TokenVerifier checks the token a player brings: game's own session token
// from a launch, or, until the Cocos client stops signing in itself (phase
// 4.6.3), auth's player token. Both carry the player's ID and a token version
// that must still be current.
type TokenVerifier struct {
	session *authx.Verifier
	player  *authx.Verifier
}

func NewTokenVerifier(session, player *authx.Verifier) *TokenVerifier {
	return &TokenVerifier{session: session, player: player}
}

func ProvideTokenVerifier(cfg *config.Config, key SessionKey, store authx.TokenVersionStore) (*TokenVerifier, error) {
	authKey, err := authx.LoadPublicKey(cfg.JWTPublicKeyFile)
	if err != nil {
		return nil, err
	}
	sessionKey := ed25519.PrivateKey(key).Public().(ed25519.PublicKey)
	return NewTokenVerifier(
		authx.NewVerifier(sessionKey, cfg.SessionIssuer, platform.AudienceGameSession, store),
		authx.NewVerifier(authKey, cfg.AuthIssuer, platform.AudiencePlayer, store),
	), nil
}

// Verify accepts a token either verifier accepts. A token that neither does
// is TokenExpired if one found it expired, otherwise InvalidToken; a failure
// to read the token version is returned as it is.
func (v *TokenVerifier) Verify(ctx context.Context, raw string) (*authx.Claims, error) {
	expired := false
	for _, one := range []*authx.Verifier{v.session, v.player} {
		claims, err := one.Verify(ctx, raw)
		switch code := errorx.GetCode(err); {
		case err == nil:
			return claims, nil
		case code == errorx.ErrorCodeTokenExpired:
			expired = true
		case code != errorx.ErrorCodeInvalidToken:
			return nil, err
		}
	}
	if expired {
		return nil, errorx.TokenExpiredError
	}
	return nil, errorx.InvalidTokenError
}

func ProvideInternalToken(cfg *config.Config) (InternalToken, error) {
	t, err := security.ReadSecretFile(cfg.InternalTokenFile)
	return InternalToken(t), err
}

// ProvideRateLimiter scales every limit by rateLimitMultiplier.
func ProvideRateLimiter(cfg *config.Config, rdb db.RedisDB) *httpx.RateLimiter {
	return httpx.NewRateLimiter(rdb.Client, RedisPrefix+"rl:").Scaled(cfg.RateLimitMultiplier)
}
