package infra

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/authx"
)

var ProvideSet = wire.NewSet(
	ProvideVersionStore,
	wire.Bind(new(authx.TokenVersionStore), new(*authx.RedisVersionStore)),
	ProvideIssuer,
	ProvideVerifier,
	ProvideSecretBox,
	ProvideInternalToken,
	ProvideCodeStore,
	ProvideRateLimiter,
)
