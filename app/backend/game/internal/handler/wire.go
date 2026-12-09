package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/frameworks/httpserver"
	"github.com/thor0155/frameworks/realtime"
)

var ProvideSet = wire.NewSet(
	NewPlayerController,
	NewMockPayController,
	NewInternalController,
	NewWSHandler,
	ProvideHttpRouters,
	ProvideRealtimeHandlers,
)

func ProvideHttpRouters(p *playerController, m *mockPayController, i *internalController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{p, m, i}
}

func ProvideRealtimeHandlers(ws *wsHandler) realtime.HandlerRegistrars {
	return realtime.HandlerRegistrars{ws}
}
