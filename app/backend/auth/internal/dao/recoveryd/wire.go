package recoveryd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewRecoveryCodeDao)
