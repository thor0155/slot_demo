// Package infra builds the shared building blocks of the game service from
// its config: the token verifier, the game session issuer, the internal token
// and the rate limiter.
package infra

import (
	"crypto/ed25519"

	"slotdemo/game/internal/config"
	"slotdemo/pkg/platform"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/httpx"
	"github.com/thor0155/go-framework/security"
)

// RedisPrefix is the Redis key prefix of the game service.
const RedisPrefix = "game:"

// authVersionPrefix is where auth keeps each player's token version. Game
// session tokens carry the version of the player token that launched them, and
// are checked against this key so a ban or a password change stops play.
const authVersionPrefix = "auth:tv:"

type InternalToken string

var ProvideSet = wire.NewSet(
	ProvideVersionStore,
	wire.Bind(new(authx.TokenVersionStore), new(*authx.RedisVersionStore)),
	ProvideSessionKey,
	ProvideSessionIssuer,
	ProvideVerifier,
	ProvideInternalToken,
	ProvideProviderSecret,
	ProvideSessionGames,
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

// ProvideVerifier checks game session tokens: signed with the session key
// (its public half), for the player ID and a token version that must still be
// current. Game accepts no other token: players arrive through a platform
// launch.
func ProvideVerifier(cfg *config.Config, key SessionKey, store authx.TokenVersionStore) *authx.Verifier {
	pub := ed25519.PrivateKey(key).Public().(ed25519.PublicKey)
	return authx.NewVerifier(pub, cfg.SessionIssuer, platform.AudienceGameSession, store)
}

// ProviderSecret signs game's calls to platform's provider API.
type ProviderSecret string

func ProvideProviderSecret(cfg *config.Config) (ProviderSecret, error) {
	t, err := security.ReadSecretFile(cfg.ProviderSecretFile)
	return ProviderSecret(t), err
}

func ProvideInternalToken(cfg *config.Config) (InternalToken, error) {
	t, err := security.ReadSecretFile(cfg.InternalTokenFile)
	return InternalToken(t), err
}

// ProvideRateLimiter scales every limit by rateLimitMultiplier.
func ProvideRateLimiter(cfg *config.Config, rdb db.RedisDB) *httpx.RateLimiter {
	return httpx.NewRateLimiter(rdb.Client, RedisPrefix+"rl:").Scaled(cfg.RateLimitMultiplier)
}
