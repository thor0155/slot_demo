package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
)

var ProvideSet = wire.NewSet(
	NewPlayerController,
	NewInternalController,
	ProvideHttpRouters,
)

func ProvideHttpRouters(p *playerController, i *internalController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{p, i}
}
