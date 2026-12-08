package server

import (
	"slotdemo/pkg/frameworks/obj"
	"slotdemo/pkg/server/https"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	https.ProvideSet,
	ProvideServerObjects,
)

type Objects obj.Objects

func ProvideServerObjects(s1 *https.HttpServer) Objects {
	return Objects{s1}
}
