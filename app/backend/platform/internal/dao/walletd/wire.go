package walletd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewWalletDao)
