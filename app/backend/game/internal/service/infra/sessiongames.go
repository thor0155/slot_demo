package infra

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/redis/go-redis/v9"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
)

// sessionGamePrefix + the SHA-256 of a session token: the game it was
// launched for. A copy of Redis holds no usable token.
const sessionGamePrefix = RedisPrefix + "session:"

// SessionGames binds each game session to the game it was launched for
// (docs/11-platform-web.md): a session plays that game only. The token
// itself carries no game (go-framework's claims have no custom fields), so the
// binding lives in Redis for the token's lifetime.
type SessionGames struct{ rdb db.RedisDB }

func ProvideSessionGames(rdb db.RedisDB) *SessionGames { return &SessionGames{rdb: rdb} }

func sessionGameKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return sessionGamePrefix + hex.EncodeToString(sum[:])
}

// Bind records the session's game until the token expires.
func (s *SessionGames) Bind(ctx context.Context, token, game string, ttl time.Duration) error {
	return errors.WithStack(s.rdb.Client().Set(ctx, sessionGameKey(token), game, ttl).Err())
}

// Game returns the session's game. A session with none (it was never bound,
// or Redis lost it) is InvalidToken: the player opens the game again.
func (s *SessionGames) Game(ctx context.Context, token string) (string, error) {
	g, err := s.rdb.Client().Get(ctx, sessionGameKey(token)).Result()
	if errors.Is(err, redis.Nil) {
		return "", errorx.InvalidTokenError
	}
	return g, errors.WithStack(err)
}
