package tokend

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewRefreshTokenDao)
