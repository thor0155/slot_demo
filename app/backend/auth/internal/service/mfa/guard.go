// Package mfa verifies TOTP codes against encrypted secrets and rejects a code
// that was already used in the same time step (replay). Consecutive wrong codes
// are counted per user: at the limit every check fails until the window ends.
// Recovery codes (package recovery) are counted with the TOTP codes, through
// Attempt, so neither can be guessed past the limit.
package mfa

import (
	"context"
	"fmt"
	"time"

	"slotdemo/auth/internal/config"
	"slotdemo/auth/internal/service/infra"
	"slotdemo/pkg/apierr"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/redis/go-redis/v9"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/security"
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

func (g *Guard) Seal(secret string) ([]byte, error) { return g.box.Seal([]byte(secret)) }

func (g *Guard) Open(sealed []byte) (string, error) {
	b, err := g.box.Open(sealed)
	return string(b), err
}

// attemptScript counts an attempt atomically and returns the new count; the
// window starts at the first attempt.
var attemptScript = redis.NewScript(`
local n = redis.call("INCR", KEYS[1])
if n == 1 then redis.call("PEXPIRE", KEYS[1], ARGV[1]) end
return n`)

// Verify checks code against secret. It returns apierr.InvalidOTPError for a
// wrong or replayed code and errorx.TooManyRequestsError once the user has
// reached the failure limit.
//
// Every attempt is counted before the code is checked, and a success resets
// the count. Counting first is what makes the limit hold under concurrency:
// parallel requests each get their own number from INCR, so at most
// maxFailures of them reach the comparison per window.
func (g *Guard) Verify(ctx context.Context, userID uint64, secret, code string) error {
	return g.Attempt(ctx, userID, func() error { return g.check(ctx, userID, secret, code) })
}

// Attempt counts one second-factor attempt of the user and runs check unless
// the user is at the failure limit (errorx.TooManyRequestsError). A nil from
// check resets the count; an error is returned as it is.
func (g *Guard) Attempt(ctx context.Context, userID uint64, check func() error) error {
	n, err := attemptScript.Run(ctx, g.client(), []string{failKey(userID)}, g.window.Milliseconds()).Int64()
	if err != nil {
		return errors.WithStack(err)
	}
	if n > g.maxFailures {
		return errorx.TooManyRequestsError
	}
	if err := check(); err != nil {
		return err
	}
	return errors.WithStack(g.client().Del(ctx, failKey(userID)).Err())
}

func (g *Guard) check(ctx context.Context, userID uint64, secret, code string) error {
	step, ok := security.VerifyTOTP(secret, code, time.Now())
	if !ok {
		return apierr.InvalidOTPError
	}
	key := fmt.Sprintf("%stotp_used:%d:%d", infra.RedisPrefix, userID, step)
	fresh, err := g.client().SetNX(ctx, key, 1, 3*security.TOTPPeriod*time.Second).Result()
	if err != nil {
		return errors.WithStack(err)
	}
	if !fresh {
		return apierr.InvalidOTPError
	}
	return nil
}

// VerifySealed opens the stored secret and verifies code.
func (g *Guard) VerifySealed(ctx context.Context, userID uint64, sealed []byte, code string) error {
	secret, err := g.Open(sealed)
	if err != nil {
		return err
	}
	return g.Verify(ctx, userID, secret, code)
}
