package handler

import (
	"slotdemo/pkg/server/health"
	"slotdemo/pkg/server/https"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	health.NewController,
	NewAuthController,
	NewMeController,
	NewInternalController,
	ProvideHttpRouters,
)

func ProvideHttpRouters(h *health.Controller, a *authController, m *meController, i *internalController) https.RouterRegistries {
	return https.RouterRegistries{h, a, m, i}
}
