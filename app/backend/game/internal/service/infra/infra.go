// Package infra builds the shared building blocks of the game service from
// its config: the player token verifier, the internal token and the rate limiter.
package infra

import (
	"slotdemo/game/internal/config"
	"slotdemo/pkg/authx"
	"slotdemo/pkg/frameworks/db"
	"slotdemo/pkg/server/httpx"

	"github.com/google/wire"
)

// RedisPrefix is the Redis key prefix of the game service.
const RedisPrefix = "game:"

// authVersionPrefix is where auth keeps each player's token version; the game
// service reads it to reject revoked tokens at once.
const authVersionPrefix = "auth:tv:"

type InternalToken string

var ProvideSet = wire.NewSet(
	ProvideVersionStore,
	wire.Bind(new(authx.TokenVersionStore), new(*authx.RedisVersionStore)),
	ProvideVerifier,
	ProvideInternalToken,
	ProvideRateLimiter,
)

func ProvideVersionStore(rdb db.RedisDB) *authx.RedisVersionStore {
	return authx.NewRedisVersionStore(rdb.Client, authVersionPrefix)
}

func ProvideVerifier(cfg *config.Config, store authx.TokenVersionStore) (*authx.Verifier, error) {
	key, err := authx.LoadPublicKey(cfg.JWTPublicKeyFile)
	if err != nil {
		return nil, err
	}
	return authx.NewVerifier(key, cfg.AuthIssuer, authx.AudiencePlayer, store), nil
}

func ProvideInternalToken(cfg *config.Config) (InternalToken, error) {
	t, err := httpx.ReadSecretFile(cfg.InternalTokenFile)
	return InternalToken(t), err
}

func ProvideRateLimiter(rdb db.RedisDB) *httpx.RateLimiter {
	return httpx.NewRateLimiter(rdb.Client, RedisPrefix+"rl:")
}
