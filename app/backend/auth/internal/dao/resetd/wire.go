package resetd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewTotpResetDao, NewTotpResetRequestDao)
