package orders

import "github.com/google/wire"

var ProvideSet = wire.NewSet(
	NewMockProvider,
	wire.Bind(new(Provider), new(*MockProvider)),
	NewService,
	NewCreditWorker,
	NewExpiryWorker,
)
