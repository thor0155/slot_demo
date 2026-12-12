package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
	"github.com/thor0155/go-framework/realtime"
)

var ProvideSet = wire.NewSet(
	NewPlayerController,
	NewInternalController,
	NewSessionController,
	NewCallbackController,
	NewWSHandler,
	ProvideHttpRouters,
	ProvideRealtimeHandlers,
)

func ProvideHttpRouters(p *playerController, s *sessionController, i *internalController,
	cb *callbackController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{p, s, i, cb}
}

func ProvideRealtimeHandlers(ws *wsHandler) realtime.HandlerRegistrars {
	return realtime.HandlerRegistrars{ws}
}
