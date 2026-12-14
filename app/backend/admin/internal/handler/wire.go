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
	NewMembersController,
	NewCatalogController,
	ProvideHttpRouters,
)

func ProvideHttpRouters(a *authController, m *meController, ad *adminsController,
	mb *membersController, ct *catalogController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{a, m, ad, mb, ct}
}
