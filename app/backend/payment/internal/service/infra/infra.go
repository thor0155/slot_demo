// Package infra builds the shared building blocks of the payment service from
// its config: the player token verifier, the internal token and the rate limiter.
package infra

import (
	"slotdemo/payment/internal/config"
	"slotdemo/pkg/platform"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/httpx"
	"github.com/thor0155/go-framework/security"
)

// RedisPrefix is the Redis key prefix of the payment service.
const RedisPrefix = "payment:"

// authVersionPrefix is where auth keeps each player's token version; reading
// it rejects revoked tokens at once.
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

// ProvideRateLimiter scales every limit by rateLimitMultiplier.
func ProvideRateLimiter(cfg *config.Config, rdb db.RedisDB) *httpx.RateLimiter {
	return httpx.NewRateLimiter(rdb.Client, RedisPrefix+"rl:").Scaled(cfg.RateLimitMultiplier)
}
