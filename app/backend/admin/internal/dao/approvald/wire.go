package approvald

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewRequestDao)
