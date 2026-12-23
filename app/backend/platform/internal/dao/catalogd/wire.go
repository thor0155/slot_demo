package catalogd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewCatalogDao)
