// Package mfa verifies TOTP codes against encrypted secrets and rejects a code
// that was already used in the same time step (replay). Consecutive wrong codes
// are counted per user: at the limit every check fails until the window ends.
package mfa

import (
	"context"
	"fmt"
	"time"

	"slotdemo/auth/internal/config"
	"slotdemo/auth/internal/service/infra"
	"slotdemo/pkg/frameworks/db"
	"slotdemo/pkg/frameworks/errorx"
	"slotdemo/pkg/security"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/redis/go-redis/v9"
)

var ProvideSet = wire.NewSet(NewGuard)

type Guard struct {
	box         *security.SecretBox
	client      func() redis.UniversalClient
	maxFailures int64
	window      time.Duration
}

// NewGuard reuses the login lockout settings for wrong TOTP codes.
func NewGuard(box *security.SecretBox, rdb db.RedisDB, cfg *config.Config) *Guard {
	return &Guard{box: box, client: rdb.Client, maxFailures: int64(cfg.LoginMaxFailures), window: cfg.LockDuration}
}

func failKey(userID uint64) string { return fmt.Sprintf("%stotp_fail:%d", infra.RedisPrefix, userID) }

// failScript counts a wrong code; the window starts at the first failure.
var failScript = redis.NewScript(`
local n = redis.call("INCR", KEYS[1])
if n == 1 then redis.call("PEXPIRE", KEYS[1], ARGV[1]) end
return n`)

func (g *Guard) Seal(secret string) ([]byte, error) { return g.box.Seal([]byte(secret)) }

func (g *Guard) Open(sealed []byte) (string, error) {
	b, err := g.box.Open(sealed)
	return string(b), err
}

// Verify checks code against the plaintext secret for userID and burns the
// matched time step so the same code cannot be used twice.
// Verify checks code against secret. It returns errorx.InvalidOTPError for a
// wrong or replayed code and errorx.TooManyRequestsError once the user has
// reached the failure limit.
func (g *Guard) Verify(ctx context.Context, userID uint64, secret, code string) error {
	n, err := g.client().Get(ctx, failKey(userID)).Int64()
	if err != nil && !errors.Is(err, redis.Nil) {
		return errors.WithStack(err)
	}
	if n >= g.maxFailures {
		return errorx.TooManyRequestsError
	}
	if err := g.check(ctx, userID, secret, code); err != nil {
		if errors.Is(err, errorx.InvalidOTPError) {
			if ferr := failScript.Run(ctx, g.client(), []string{failKey(userID)}, g.window.Milliseconds()).Err(); ferr != nil {
				return errors.WithStack(ferr)
			}
		}
		return err
	}
	return errors.WithStack(g.client().Del(ctx, failKey(userID)).Err())
}

func (g *Guard) check(ctx context.Context, userID uint64, secret, code string) error {
	step, ok := security.VerifyTOTP(secret, code, time.Now())
	if !ok {
		return errorx.InvalidOTPError
	}
	key := fmt.Sprintf("%stotp_used:%d:%d", infra.RedisPrefix, userID, step)
	fresh, err := g.client().SetNX(ctx, key, 1, 3*security.TOTPPeriod*time.Second).Result()
	if err != nil {
		return errors.WithStack(err)
	}
	if !fresh {
		return errorx.InvalidOTPError
	}
	return nil
}

func (g *Guard) VerifySealed(ctx context.Context, userID uint64, sealed []byte, code string) error {
	secret, err := g.Open(sealed)
	if err != nil {
		return err
	}
	return g.Verify(ctx, userID, secret, code)
}
