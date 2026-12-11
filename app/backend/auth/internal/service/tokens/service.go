// Package tokens issues token pairs and implements refresh token rotation
// with reuse detection (see docs/01-auth-service.md).
package tokens

import (
	"context"
	"strconv"
	"time"

	"slotdemo/auth/internal/config"
	"slotdemo/auth/internal/dao/tokend"
	"slotdemo/auth/internal/dao/userd"
	"slotdemo/auth/internal/model"
	"slotdemo/auth/internal/model/entity"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/security"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService)

type Service struct {
	cfg      *config.Config
	issuer   *authx.Issuer
	versions authx.TokenVersionStore
	tokens   tokend.RefreshTokenDao
	users    userd.UserDao
	mysql    db.MysqlDB
	logger   *zap.Logger
}

func NewService(cfg *config.Config, issuer *authx.Issuer, versions authx.TokenVersionStore,
	tokens tokend.RefreshTokenDao, users userd.UserDao, mysql db.MysqlDB, logger *zap.Logger) *Service {
	return &Service{cfg: cfg, issuer: issuer, versions: versions, tokens: tokens, users: users, mysql: mysql, logger: logger.Named("tokens")}
}

func hashToken(raw string) []byte { return security.SHA256(raw) }

// Issue creates a refresh token row (new family) and an access token for u.
func (s *Service) Issue(ctx context.Context, tx *gorm.DB, u *entity.User, meta model.ClientMeta) (*model.TokenPair, error) {
	pair, _, err := s.issue(ctx, tx, u, meta, "")
	return pair, err
}

func (s *Service) issue(ctx context.Context, tx *gorm.DB, u *entity.User, meta model.ClientMeta, familyID string) (*model.TokenPair, uint64, error) {
	if familyID == "" {
		f, err := security.RandomToken(16)
		if err != nil {
			return nil, 0, err
		}
		familyID = f
	}
	raw, err := security.RandomToken(32)
	if err != nil {
		return nil, 0, err
	}
	row := &entity.RefreshToken{
		UserID:    u.ID,
		FamilyID:  familyID,
		TokenHash: hashToken(raw),
		ExpiresAt: time.Now().Add(s.cfg.RefreshTTL),
		UserAgent: meta.UserAgent,
		IP:        meta.IP,
	}
	if err := s.tokens.Create(tx, row); err != nil {
		return nil, 0, err
	}

	sub := strconv.FormatUint(u.ID, 10)
	if err := s.versions.SetVersion(ctx, sub, u.TokenVersion); err != nil {
		return nil, 0, err
	}
	access, _, err := s.issuer.Issue(sub, u.TokenVersion)
	if err != nil {
		return nil, 0, err
	}
	return &model.TokenPair{
		AccessToken:  access,
		RefreshToken: raw,
		TokenType:    "Bearer",
		ExpiresIn:    int64(s.issuer.TTL().Seconds()),
		User:         model.NewUserView(u),
	}, row.ID, nil
}

// Refresh rotates a refresh token. Presenting a token that was already rotated
// or revoked is treated as theft: the whole family is revoked.
func (s *Service) Refresh(ctx context.Context, raw string, meta model.ClientMeta) (*model.TokenPair, error) {
	var pair *model.TokenPair
	var reused bool
	err := s.mysql.Session().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		t, err := s.tokens.FindByHashForUpdate(tx, hashToken(raw))
		if err != nil {
			return err
		}
		if t == nil {
			return errorx.InvalidTokenError
		}
		now := time.Now()
		if t.RevokedAt != nil {
			reused = true
			return s.tokens.RevokeFamily(tx, t.FamilyID, now)
		}
		if now.After(t.ExpiresAt) {
			return errorx.InvalidTokenError
		}
		u, err := s.users.FindByID(tx, t.UserID)
		if err != nil {
			return err
		}
		if u == nil || u.Status != entity.UserStatusActive {
			return errorx.InvalidTokenError
		}
		var newID uint64
		pair, newID, err = s.issue(ctx, tx, u, meta, t.FamilyID)
		if err != nil {
			return err
		}
		return s.tokens.MarkReplaced(tx, t.ID, newID, now)
	})
	if err != nil {
		return nil, err
	}
	if reused {
		s.logger.Warn("refresh token reuse detected; family revoked", zap.String("ip", meta.IP))
		return nil, errorx.InvalidTokenError
	}
	return pair, nil
}

// Logout revokes the family of the given refresh token. Unknown tokens are ignored.
func (s *Service) Logout(ctx context.Context, raw string) error {
	sess := s.mysql.Session().WithContext(ctx)
	t, err := s.tokens.FindByHash(sess, hashToken(raw))
	if err != nil || t == nil {
		return err
	}
	return s.tokens.RevokeFamily(sess, t.FamilyID, time.Now())
}

// RevokeAll bumps the user's token version and revokes every refresh token,
// inside tx. Call PublishVersion after the transaction commits.
func (s *Service) RevokeAll(tx *gorm.DB, userID uint64) (uint32, error) {
	tv, err := s.users.IncrementTokenVersion(tx, userID)
	if err != nil {
		return 0, err
	}
	return tv, s.tokens.RevokeAllForUser(tx, userID, time.Now())
}

// PublishVersion makes a bumped token version effective for access tokens.
func (s *Service) PublishVersion(ctx context.Context, userID uint64, tv uint32) error {
	return s.versions.SetVersion(ctx, strconv.FormatUint(userID, 10), tv)
}
