package orderd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewOrderDao)
