package platformclient

import "github.com/google/wire"

var ProvideSet = wire.NewSet(New)
