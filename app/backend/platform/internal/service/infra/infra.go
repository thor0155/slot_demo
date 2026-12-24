// Package infra builds the shared building blocks of the platform service from
// its config: the player token verifier, the internal token, the box that
// seals provider secrets and the rate limiter.
package infra

import (
	"slotdemo/pkg/platform"
	"slotdemo/platform/internal/config"

	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/httpx"
	"github.com/thor0155/go-framework/security"
)

// RedisPrefix is the Redis key prefix of the platform service.
const RedisPrefix = "platform:"

// authVersionPrefix is where auth keeps each player's token version; the platform
// service reads it to reject revoked tokens at once.
const authVersionPrefix = "auth:tv:"

type InternalToken string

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

// ProviderSecretBox seals the providers' API secrets at rest. Platform
// needs a secret itself to check a signature, so it keeps it sealed rather
// than hashed.
type ProviderSecretBox struct{ *security.SecretBox }

func ProvideProviderSecretBox(cfg *config.Config) (*ProviderSecretBox, error) {
	b, err := security.NewSecretBoxFromFile(cfg.ProviderSecretKeyFile)
	return &ProviderSecretBox{b}, err
}

func ProvideInternalToken(cfg *config.Config) (InternalToken, error) {
	t, err := security.ReadSecretFile(cfg.InternalTokenFile)
	return InternalToken(t), err
}

// ProvideRateLimiter scales every limit by rateLimitMultiplier.
func ProvideRateLimiter(cfg *config.Config, rdb db.RedisDB) *httpx.RateLimiter {
	return httpx.NewRateLimiter(rdb.Client, RedisPrefix+"rl:").Scaled(cfg.RateLimitMultiplier)
}
