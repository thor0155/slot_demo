package limitd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewLimitDao)
