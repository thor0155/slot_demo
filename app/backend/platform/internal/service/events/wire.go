package events

import "github.com/google/wire"

var ProvideSet = wire.NewSet(ProvideStore, NewWriter, ProvideWorker)
