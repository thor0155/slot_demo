package mockgw

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewGateway)
