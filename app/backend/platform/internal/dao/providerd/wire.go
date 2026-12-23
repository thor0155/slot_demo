package providerd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewProviderDao)
