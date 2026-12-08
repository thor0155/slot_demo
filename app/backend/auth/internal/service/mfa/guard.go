// Package mfa verifies TOTP codes against encrypted secrets and rejects a code
// that was already used in the same time step (replay).
package mfa

import (
	"context"
	"fmt"
	"time"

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
	box    *security.SecretBox
	client func() redis.UniversalClient
}

func NewGuard(box *security.SecretBox, rdb db.RedisDB) *Guard {
	return &Guard{box: box, client: rdb.Client}
}

func (g *Guard) Seal(secret string) ([]byte, error) { return g.box.Seal([]byte(secret)) }

func (g *Guard) Open(sealed []byte) (string, error) {
	b, err := g.box.Open(sealed)
	return string(b), err
}

// Verify checks code against the plaintext secret for userID and burns the
// matched time step so the same code cannot be used twice.
func (g *Guard) Verify(ctx context.Context, userID uint64, secret, code string) error {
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

// VerifySealed opens the stored secret and verifies code.
func (g *Guard) VerifySealed(ctx context.Context, userID uint64, sealed []byte, code string) error {
	secret, err := g.Open(sealed)
	if err != nil {
		return err
	}
	return g.Verify(ctx, userID, secret, code)
}
