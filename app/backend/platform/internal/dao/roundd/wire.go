package roundd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewRoundDao)
