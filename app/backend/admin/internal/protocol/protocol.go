// Package protocol defines the WebSocket messages of the admin service's live
// dashboard (docs/07-protocol.md#admin-web-opcodes). Each frame carries a
// 1-byte message type and a msgpack payload. admin-web mirrors these in
// src/live/protocol.ts.
package protocol

import "github.com/thor0155/go-framework/realtime"

// Message types. Never renumber: admin-web depends on them.
const (
	TypeHello         realtime.MessageType = 1  // C→S Hello
	TypeWelcome       realtime.MessageType = 2  // S→C Welcome
	TypePing          realtime.MessageType = 3  // C→S (empty)
	TypePong          realtime.MessageType = 4  // S→C (empty)
	TypeDashboardTick realtime.MessageType = 40 // S→C Dashboard
	TypeRoundFeed     realtime.MessageType = 41 // S→C Round
	TypeBigWin        realtime.MessageType = 42 // S→C Round
	TypeError         realtime.MessageType = 99 // S→C Error
)

// DashboardGroup is the group of every open dashboard, on any node.
const DashboardGroup = "dashboard"

type Hello struct {
	Token string `msgpack:"token"` // the admin access token
}

type Welcome struct {
	AdminID    string `msgpack:"admin_id"`
	ServerTime int64  `msgpack:"server_time"` // unix milliseconds
}

type Error struct {
	Code    string `msgpack:"code"`
	Message string `msgpack:"message"`
}
