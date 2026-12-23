package mfa

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewGuard)
