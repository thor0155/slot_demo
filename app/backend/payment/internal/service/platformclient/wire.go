package platformclient

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/obj"
)

var ProvideSet = wire.NewSet(
	New,
	ProvideObjects,
	wire.Bind(new(Wallets), new(*Client)),
	wire.Bind(new(Deposits), new(*Client)),
)

type Objects obj.Objects

// ProvideObjects lists the connection, so the lifecycle closes it.
func ProvideObjects(c *Client) Objects { return Objects{c.conn} }
