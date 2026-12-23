package providers

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewService)
