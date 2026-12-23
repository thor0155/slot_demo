package members

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewService, NewRecords)
