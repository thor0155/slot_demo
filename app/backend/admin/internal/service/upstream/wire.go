package upstream

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/obj"
)

var ProvideSet = wire.NewSet(New, ProvideObjects)

type Objects obj.Objects

// ProvideObjects lists the gRPC connections, so the lifecycle closes them.
func ProvideObjects(s *Services) Objects {
	out := make(Objects, len(s.conns))
	for i, c := range s.conns {
		out[i] = c
	}
	return out
}
