package admind

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewAdminDao)
