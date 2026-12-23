package settingd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewSettingDao)
