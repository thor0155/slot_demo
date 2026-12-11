// Package infra builds the shared building blocks of the game service from
// its config: the player token verifier, the internal token and the rate limiter.
package infra

import (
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
	return authx.NewVerifier(key, cfg.AuthIssuer, platform.AudiencePlayer, store), nil
}

func ProvideInternalToken(cfg *config.Config) (InternalToken, error) {
	t, err := security.ReadSecretFile(cfg.InternalTokenFile)
	return InternalToken(t), err
}

func ProvideRateLimiter(rdb db.RedisDB) *httpx.RateLimiter {
	return httpx.NewRateLimiter(rdb.Client, RedisPrefix+"rl:")
}
