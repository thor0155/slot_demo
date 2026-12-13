package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
)

var ProvideSet = wire.NewSet(
	NewPlayerController,
	NewMockPayController,
	NewInternalController,
	ProvideHttpRouters,
)

func ProvideHttpRouters(p *playerController, m *mockPayController, i *internalController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{p, m, i}
}
