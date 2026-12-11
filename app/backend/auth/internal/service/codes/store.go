// Package codes stores one-time email verification codes in Redis. Only a
// hash of each code is kept, with an attempt counter and a resend cooldown.
package codes

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"time"

	"slotdemo/auth/internal/config"
	"slotdemo/auth/internal/service/infra"
	"slotdemo/pkg/apierr"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/redis/go-redis/v9"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/security"
)

type Purpose string

const (
	PurposeRegister Purpose = "register"
	PurposeReset    Purpose = "reset"
	PurposeNotice   Purpose = "notice" // cooldown only: "already registered" mails
)

var ProvideSet = wire.NewSet(NewStore)

type Store struct {
	client      func() redis.UniversalClient
	ttl         time.Duration
	cooldown    time.Duration
	maxAttempts int64
}

func NewStore(rdb db.RedisDB, cfg *config.Config) *Store {
	return &Store{client: rdb.Client, ttl: cfg.VerifyCodeTTL, cooldown: cfg.ResendCooldown, maxAttempts: cfg.MaxCodeAttempts}
}

func codeKey(p Purpose, email string) string {
	return infra.RedisPrefix + "verify:" + string(p) + ":" + email
}
func cdKey(p Purpose, email string) string {
	return infra.RedisPrefix + "verify_cd:" + string(p) + ":" + email
}

func digest(p Purpose, email, code string) string {
	return hex.EncodeToString(security.SHA256(string(p), email, code))
}

// TakeCooldown reports whether a mail of this purpose may be sent now, and if
// so starts the cooldown.
func (s *Store) TakeCooldown(ctx context.Context, p Purpose, email string) (bool, error) {
	ok, err := s.client().SetNX(ctx, cdKey(p, email), 1, s.cooldown).Result()
	return ok, errors.WithStack(err)
}

// Issue creates a new code, replacing any previous one. Callers check the
// cooldown first with TakeCooldown.
func (s *Store) Issue(ctx context.Context, p Purpose, email string) (string, error) {
	code, err := security.RandomDigits(6)
	if err != nil {
		return "", err
	}
	key := codeKey(p, email)
	pipe := s.client().TxPipeline()
	pipe.Del(ctx, key)
	pipe.HSet(ctx, key, "h", digest(p, email, code), "n", 0)
	pipe.Expire(ctx, key, s.ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return "", errors.WithStack(err)
	}
	return code, nil
}

// verifyScript counts the attempt and returns the stored hash, or "" when the
// code is missing or its attempts are used up (then it is deleted).
var verifyScript = redis.NewScript(`
if redis.call("EXISTS", KEYS[1]) == 0 then return "" end
local n = redis.call("HINCRBY", KEYS[1], "n", 1)
if n > tonumber(ARGV[1]) then redis.call("DEL", KEYS[1]) return "" end
return redis.call("HGET", KEYS[1], "h")`)

// Check counts an attempt and reports whether code matches, leaving the code in
// place so the caller can run further checks before Consume. Returns
// apierr.InvalidOTPError on a mismatch or when no code is left.
func (s *Store) Check(ctx context.Context, p Purpose, email, code string) error {
	stored, err := verifyScript.Run(ctx, s.client(), []string{codeKey(p, email)}, s.maxAttempts).Text()
	if err != nil {
		return errors.WithStack(err)
	}
	want := digest(p, email, code)
	if stored == "" || subtle.ConstantTimeCompare([]byte(stored), []byte(want)) != 1 {
		return apierr.InvalidOTPError
	}
	return nil
}

// Consume deletes the code so it cannot be used again.
func (s *Store) Consume(ctx context.Context, p Purpose, email string) error {
	return errors.WithStack(s.client().Del(ctx, codeKey(p, email)).Err())
}

// Verify checks and consumes the code; returns apierr.InvalidOTPError otherwise.
func (s *Store) Verify(ctx context.Context, p Purpose, email, code string) error {
	if err := s.Check(ctx, p, email, code); err != nil {
		return err
	}
	return s.Consume(ctx, p, email)
}
