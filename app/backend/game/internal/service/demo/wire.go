package demo

import "github.com/google/wire"

var ProvideSet = wire.NewSet(ProvideStore, ProvideIssuer, ProvideVerifier)
