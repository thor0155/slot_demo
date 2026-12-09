package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/frameworks/httpserver"
)

var ProvideSet = wire.NewSet(
	ProvideHttpRouters,
)

func ProvideHttpRouters() httpserver.RouterRegistries {
	return httpserver.RouterRegistries{}
}
