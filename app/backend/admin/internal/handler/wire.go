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
	ProvideHttpRouters,
)

func ProvideHttpRouters(a *authController, m *meController, ad *adminsController,
	mb *membersController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{a, m, ad, mb}
}
