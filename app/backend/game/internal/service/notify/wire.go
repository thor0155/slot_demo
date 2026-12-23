package notify

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewNotifier)
