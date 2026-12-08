package loginlogd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewLoginLogDao)
