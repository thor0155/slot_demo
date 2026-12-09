package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/frameworks/httpserver"
)

var ProvideSet = wire.NewSet(
	NewPlayerController,
	NewMockPayController,
	ProvideHttpRouters,
)

func ProvideHttpRouters(p *playerController, m *mockPayController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{p, m}
}
