package handler

import (
	"slotdemo/pkg/server/health"
	"slotdemo/pkg/server/https"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	health.NewController,
	ProvideHttpRouters,
)

func ProvideHttpRouters(h *health.Controller) https.RouterRegistries {
	return https.RouterRegistries{h}
}
