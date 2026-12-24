// Package notify pushes realtime messages to players on any game node.
// Delivery is at most once: clients re-fetch state (balance, orders) over
// HTTP when they reconnect.
package notify

import (
	"context"
	"strconv"

	"slotdemo/game/internal/protocol"

	"github.com/thor0155/go-framework/realtime"
	"github.com/vmihailenco/msgpack/v5"
	"go.uber.org/zap"
)

// PlayersGroup holds every connected player session (for the online list).
const PlayersGroup = "players"

type Notifier struct {
	client realtime.Client
	logger *zap.Logger
}

func NewNotifier(client realtime.Client, logger *zap.Logger) *Notifier {
	return &Notifier{client: client, logger: logger.Named("notify")}
}

// Identity is the realtime identity of a player.
func Identity(userID uint64) string { return strconv.FormatUint(userID, 10) }

// DemoIdentity is the realtime identity of a demo session (wallet id): it
// cannot be taken for a player's, which is a number.
func DemoIdentity(id string) string { return "demo:" + id }

// Balance tells the player's sessions their new balance. Failures are only
// logged: the money already moved and the client can re-fetch it.
func (n *Notifier) Balance(ctx context.Context, userID uint64, balance int64, reason, refID string) {
	b, _ := msgpack.Marshal(protocol.BalanceUpdate{Balance: balance, Reason: reason, RefID: refID})
	if err := n.client.SendToUser(ctx, Identity(userID), protocol.TypeBalanceUpdate, b); err != nil {
		n.logger.Warn("push balance", zap.Uint64("user", userID), zap.Error(err))
	}
}

// Kick tells every session of the player why, then closes them.
func (n *Notifier) Kick(ctx context.Context, userID uint64, reason string) (int, error) {
	return n.KickIdentity(ctx, Identity(userID), reason)
}

// KickIdentity tells every session of the identity why, then closes them.
func (n *Notifier) KickIdentity(ctx context.Context, identity, reason string) (int, error) {
	sessions, err := n.client.UserSessions(ctx, identity)
	if err != nil {
		return 0, err
	}
	b, _ := msgpack.Marshal(protocol.Kicked{Reason: reason})
	for _, m := range sessions {
		_ = n.client.SendToSession(ctx, m.SessionID, protocol.TypeKicked, b)
		if err := n.client.Kick(ctx, m.SessionID, reason); err != nil {
			return 0, err
		}
	}
	return len(sessions), nil
}

// Online lists the identities of connected players, cluster-wide.
func (n *Notifier) Online(ctx context.Context) ([]string, error) {
	members, err := n.client.GroupMembers(ctx, PlayersGroup)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var ids []string
	for _, m := range members {
		if m.Identity != "" && !seen[m.Identity] {
			seen[m.Identity] = true
			ids = append(ids, m.Identity)
		}
	}
	return ids, nil
}
