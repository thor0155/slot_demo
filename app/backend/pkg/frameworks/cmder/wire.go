package cmder

import (
	"slotdemo/pkg/frameworks/obj"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	NewCmderConfig,
	NewCmderServer,
	ProvideObjects,
)

type Objects obj.Objects

func ProvideObjects(cmderServer *Server) Objects {
	return Objects{cmderServer}
}
