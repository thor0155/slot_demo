package spins

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewService, NewRecovery)
