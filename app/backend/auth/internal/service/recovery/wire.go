package recovery

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewService)
