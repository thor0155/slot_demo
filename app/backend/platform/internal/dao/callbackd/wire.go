package callbackd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewCallbackDao)
