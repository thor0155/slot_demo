package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
)

var ProvideSet = wire.NewSet(
	NewAuthenticated,
	NewAuthController,
	NewMeController,
	NewAdminsController,
	ProvideHttpRouters,
)

func ProvideHttpRouters(a *authController, m *meController, ad *adminsController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{a, m, ad}
}
