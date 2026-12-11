package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
	"github.com/thor0155/go-framework/realtime"
)

var ProvideSet = wire.NewSet(
	NewPlayerController,
	NewInternalController,
	NewWSHandler,
	ProvideHttpRouters,
	ProvideRealtimeHandlers,
)

func ProvideHttpRouters(p *playerController, i *internalController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{p, i}
}

func ProvideRealtimeHandlers(ws *wsHandler) realtime.HandlerRegistrars {
	return realtime.HandlerRegistrars{ws}
}
