// Package stepup asks for a fresh TOTP code before a sensitive action, even
// within a session (docs/04-admin-service.md#step-up). A right code opens a
// grant: a random token, good for config stepUpWindow (5 minutes), that the
// admin web sends in the X-Step-Up header. Only its hash is kept in Redis,
// with the admin's token version, so the grant belongs to the client that
// typed the code (another session of the admin has no token) and ends with
// the admin's sessions (a password change, a role or status change, a TOTP
// reset).
package stepup

import (
	"context"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"

	"slotdemo/admin/internal/config"
	"slotdemo/admin/internal/model"
	"slotdemo/admin/internal/model/entity"
	"slotdemo/admin/internal/service/audit"
	"slotdemo/admin/internal/service/infra"
	"slotdemo/admin/internal/service/mfa"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/redis/go-redis/v9"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/security"
)

var ProvideSet = wire.NewSet(NewService)

type Service struct {
	window time.Duration
	mfa    *mfa.Guard
	audit  *audit.Service
	client func() redis.UniversalClient
}

func NewService(cfg *config.Config, g *mfa.Guard, au *audit.Service, rdb db.RedisDB) *Service {
	return &Service{window: cfg.StepUpWindow, mfa: g, audit: au, client: rdb.Client}
}

func key(adminID uint64, token string) string {
	return fmt.Sprintf("%sstepup:%d:%s", infra.RedisPrefix, adminID, hex.EncodeToString(security.SHA256(token)))
}

// Open checks code against the admin's authenticator (wrong codes count
// toward the same lock as at sign-in) and returns a new grant.
func (s *Service) Open(ctx context.Context, a *entity.AdminUser, code, ip string) (*model.StepUp, error) {
	if err := s.mfa.VerifySealed(ctx, a.ID, a.TotpSecretEnc, code); err != nil {
		return nil, err
	}
	token, err := security.RandomToken(32)
	if err != nil {
		return nil, err
	}
	until := time.Now().Add(s.window)
	// who raised their access and when, before the grant exists: no grant
	// goes unaudited (an entry whose grant then failed only over-reports)
	if err := s.audit.Write(ctx, audit.Entry{AdminID: a.ID, Action: audit.ActionAdminStepUp, TargetType: audit.TargetAdmin,
		TargetID: strconv.FormatUint(a.ID, 10), After: map[string]any{"until": until.UTC()}, IP: ip}); err != nil {
		return nil, err
	}
	if err := s.client().Set(ctx, key(a.ID, token), a.TokenVersion, s.window).Err(); err != nil {
		return nil, errors.WithStack(err)
	}
	return &model.StepUp{Token: token, Until: until}, nil
}

// Valid reports whether token is an open grant of a, given in a's current
// sessions (the token version it was opened with).
func (s *Service) Valid(ctx context.Context, a *entity.AdminUser, token string) (bool, error) {
	if token == "" || len(token) > 128 {
		return false, nil
	}
	v, err := s.client().Get(ctx, key(a.ID, token)).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, errors.WithStack(err)
	}
	return v == strconv.FormatUint(uint64(a.TokenVersion), 10), nil
}
