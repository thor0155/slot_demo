package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
)

var ProvideSet = wire.NewSet(
	NewAuthController,
	NewMeController,
	NewInternalController,
	ProvideHttpRouters,
)

func ProvideHttpRouters(a *authController, m *meController, i *internalController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{a, m, i}
}
