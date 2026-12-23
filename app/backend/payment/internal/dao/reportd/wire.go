package reportd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewReportDao)
