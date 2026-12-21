package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
	"github.com/thor0155/go-framework/realtime"
)

var ProvideSet = wire.NewSet(
	NewAuthenticated,
	NewAuthController,
	NewMeController,
	NewAdminsController,
	NewMembersController,
	NewCatalogController,
	NewDashboardController,
	NewFinanceController,
	NewApprovalsController,
	NewWSHandler,
	ProvideHttpRouters,
	ProvideRealtimeHandlers,
)

func ProvideHttpRouters(a *authController, m *meController, ad *adminsController,
	mb *membersController, ct *catalogController, d *dashboardController, f *financeController,
	ap *approvalsController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{a, m, ad, mb, ct, d, f, ap}
}

func ProvideRealtimeHandlers(ws *wsHandler) realtime.HandlerRegistrars {
	return realtime.HandlerRegistrars{ws}
}
