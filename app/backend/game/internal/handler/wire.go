package handler

import (
	"slotdemo/pkg/frameworks/realtime"
	"slotdemo/pkg/server/health"
	"slotdemo/pkg/server/https"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	health.NewController,
	NewPlayerController,
	NewMockPayController,
	NewInternalController,
	NewWSHandler,
	ProvideHttpRouters,
	ProvideRealtimeHandlers,
)

func ProvideHttpRouters(h *health.Controller, p *playerController, m *mockPayController, i *internalController) https.RouterRegistries {
	return https.RouterRegistries{h, p, m, i}
}

func ProvideRealtimeHandlers(ws *wsHandler) realtime.HandlerRegistrars {
	return realtime.HandlerRegistrars{ws}
}
