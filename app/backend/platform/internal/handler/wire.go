package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
)

var ProvideSet = wire.NewSet(
	NewPlayerController,
	NewInternalController,
	NewProviderController,
	NewReportsController,
	ProvideHttpRouters,
)

func ProvideHttpRouters(p *playerController, i *internalController, pv *providerController,
	r *reportsController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{p, i, pv, r}
}
