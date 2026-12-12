// Package infra builds the shared building blocks of the auth service from its
// config: signing keys, the token version store, the TOTP secret box, the
// internal token and the rate limiter.
package infra

import (
	"slotdemo/auth/internal/config"
	"slotdemo/pkg/platform"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/httpx"
	"github.com/thor0155/go-framework/security"
)

// Redis key prefix of the auth service.
const RedisPrefix = "auth:"

type InternalToken string

var ProvideSet = wire.NewSet(
	ProvideVersionStore,
	wire.Bind(new(authx.TokenVersionStore), new(*authx.RedisVersionStore)),
	ProvideIssuer,
	ProvideVerifier,
	ProvideSecretBox,
	ProvideInternalToken,
	ProvideRateLimiter,
)

func ProvideVersionStore(rdb db.RedisDB) *authx.RedisVersionStore {
	return authx.NewRedisVersionStore(rdb.Client, RedisPrefix+"tv:")
}

func ProvideIssuer(cfg *config.Config) (*authx.Issuer, error) {
	key, err := authx.LoadPrivateKey(cfg.JWTPrivateKeyFile)
	if err != nil {
		return nil, err
	}
	return authx.NewIssuer(key, cfg.Issuer, platform.AudiencePlayer, cfg.AccessTTL), nil
}

func ProvideVerifier(cfg *config.Config, store authx.TokenVersionStore) (*authx.Verifier, error) {
	key, err := authx.LoadPublicKey(cfg.JWTPublicKeyFile)
	if err != nil {
		return nil, err
	}
	return authx.NewVerifier(key, cfg.Issuer, platform.AudiencePlayer, store), nil
}

func ProvideSecretBox(cfg *config.Config) (*security.SecretBox, error) {
	return security.NewSecretBoxFromFile(cfg.TOTPKeyFile)
}

func ProvideInternalToken(cfg *config.Config) (InternalToken, error) {
	t, err := security.ReadSecretFile(cfg.InternalTokenFile)
	return InternalToken(t), err
}

// ProvideRateLimiter scales every limit by rateLimitMultiplier.
func ProvideRateLimiter(cfg *config.Config, rdb db.RedisDB) *httpx.RateLimiter {
	return httpx.NewRateLimiter(rdb.Client, RedisPrefix+"rl:").Scaled(cfg.RateLimitMultiplier)
}
