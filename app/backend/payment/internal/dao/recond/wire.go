package recond

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewReconDao)
