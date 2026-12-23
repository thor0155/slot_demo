package monitor

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/obj"
)

var ProvideSet = wire.NewSet(ProvideStats, NewService, NewGuard, NewConsumer, NewPusher, ProvideObjects)

// Objects are the dashboard's background workers.
type Objects obj.Objects

func ProvideObjects(c *Consumer, p *Pusher) Objects { return Objects{c, p} }
