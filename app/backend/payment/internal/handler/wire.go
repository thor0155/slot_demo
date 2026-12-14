package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
)

var ProvideSet = wire.NewSet(
	NewPlayerController,
	NewMockPayController,
	NewInternalController,
	NewFinanceController,
	ProvideHttpRouters,
)

func ProvideHttpRouters(p *playerController, m *mockPayController, i *internalController, f *financeController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{p, m, i, f}
}
