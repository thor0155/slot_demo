// Package sessions signs admins in and keeps their sessions: the password,
// then always a TOTP code (a first login enrolls TOTP before anything else),
// short access tokens, and refresh tokens that rotate with reuse detection
// (docs/04-admin-service.md).
package sessions

import (
	"context"
	"strconv"
	"strings"
	"time"

	"slotdemo/admin/internal/config"
	"slotdemo/admin/internal/dao/admind"
	"slotdemo/admin/internal/dao/tokend"
	"slotdemo/admin/internal/model"
	"slotdemo/admin/internal/model/entity"
	"slotdemo/admin/internal/service/audit"
	"slotdemo/admin/internal/service/infra"
	"slotdemo/admin/internal/service/mfa"
	"slotdemo/pkg/apierr"

	"github.com/cockroachdb/errors"
	"github.com/redis/go-redis/v9"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/security"
	"github.com/thor0155/go-framework/security/otp"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

type Service struct {
	cfg      *config.Config
	mysql    db.MysqlDB
	redis    func() redis.UniversalClient
	admins   admind.AdminDao
	tokens   tokend.RefreshTokenDao
	issuer   *authx.Issuer
	versions authx.TokenVersionStore
	mfa      *mfa.Guard
	audit    *audit.Service
	logger   *zap.Logger
}

func NewService(cfg *config.Config, mysql db.MysqlDB, rdb db.RedisDB, admins admind.AdminDao, tokens tokend.RefreshTokenDao,
	issuer *authx.Issuer, versions authx.TokenVersionStore, guard *mfa.Guard, auditSvc *audit.Service, logger *zap.Logger) *Service {
	return &Service{cfg: cfg, mysql: mysql, redis: rdb.Client, admins: admins, tokens: tokens, issuer: issuer,
		versions: versions, mfa: guard, audit: auditSvc, logger: logger.Named("sessions")}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

func loginKey(kind, token string) string { return infra.RedisPrefix + kind + ":" + token }

// NormalizeEmail lowercases and trims an email.
func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// Login checks the password. It never completes a login: an admin with TOTP
// gets an mfa_token for LoginMFA; one without (a first login, or after a
// reset) gets an enroll_token and a new secret for EnrollTOTP.
func (s *Service) Login(ctx context.Context, email, password string) (*model.LoginStep, error) {
	a, err := s.admins.FindByEmail(s.db(ctx), NormalizeEmail(email))
	if err != nil {
		return nil, err
	}
	if a == nil || a.Status != entity.StatusActive {
		security.BurnPasswordCheck(password)
		return nil, apierr.InvalidCredentialsError
	}
	if a.LockedUntil != nil && time.Now().Before(*a.LockedUntil) {
		security.BurnPasswordCheck(password)
		return nil, apierr.InvalidCredentialsError
	}
	ok, err := security.VerifyPassword(a.PasswordHash, password)
	if err != nil {
		return nil, err
	}
	if !ok {
		if err := s.recordFailure(ctx, a.ID); err != nil {
			return nil, err
		}
		return nil, apierr.InvalidCredentialsError
	}

	token, err := security.RandomToken(32)
	if err != nil {
		return nil, err
	}
	if a.TotpEnabled {
		if err := s.saveStep(ctx, loginKey("mfa", token), a.ID, nil); err != nil {
			return nil, err
		}
		return &model.LoginStep{MfaRequired: true, MfaToken: token}, nil
	}
	secret, err := otp.NewTOTPSecret()
	if err != nil {
		return nil, err
	}
	uri, err := otp.TOTPURI(s.cfg.TOTPIssuer, a.Email, secret)
	if err != nil {
		return nil, err
	}
	sealed, err := s.mfa.Seal(secret)
	if err != nil {
		return nil, err
	}
	if err := s.saveStep(ctx, loginKey("enroll", token), a.ID, sealed); err != nil {
		return nil, err
	}
	return &model.LoginStep{EnrollRequired: true, EnrollToken: token, Secret: secret, OtpauthURI: uri}, nil
}

func (s *Service) saveStep(ctx context.Context, key string, adminID uint64, sealed []byte) error {
	pipe := s.redis().TxPipeline()
	values := []any{"uid", adminID, "n", 0}
	if sealed != nil {
		values = append(values, "secret", sealed)
	}
	pipe.HSet(ctx, key, values...)
	pipe.Expire(ctx, key, s.cfg.LoginTokenTTL)
	_, err := pipe.Exec(ctx)
	return errors.WithStack(err)
}

// recordFailure counts a bad password and locks the admin at the limit.
func (s *Service) recordFailure(ctx context.Context, adminID uint64) error {
	return s.db(ctx).Transaction(func(tx *gorm.DB) error {
		a, err := s.admins.FindByIDForUpdate(tx, adminID)
		if err != nil || a == nil {
			return err
		}
		n := a.FailedLoginCount + 1
		values := map[string]any{"failed_login_count": n}
		if n >= s.cfg.LoginMaxFailures {
			values["failed_login_count"] = 0
			values["locked_until"] = time.Now().Add(s.cfg.LockDuration)
			s.logger.Warn("admin locked after failed logins", zap.Uint64("admin", adminID))
		}
		return s.admins.Update(tx, adminID, values)
	})
}

// stepScript counts the attempt and returns {uid, secret}, or nothing when
// the token is unknown or out of attempts (then it is deleted).
var stepScript = redis.NewScript(`
if redis.call("EXISTS", KEYS[1]) == 0 then return {} end
local n = redis.call("HINCRBY", KEYS[1], "n", 1)
if n > tonumber(ARGV[1]) then redis.call("DEL", KEYS[1]) return {} end
return redis.call("HMGET", KEYS[1], "uid", "secret")`)

// step reads a login step token (counting the attempt) and its admin.
func (s *Service) step(ctx context.Context, key string) (*entity.AdminUser, []byte, error) {
	res, err := stepScript.Run(ctx, s.redis(), []string{key}, s.cfg.MaxCodeAttempts).Slice()
	if err != nil {
		return nil, nil, errors.WithStack(err)
	}
	if len(res) != 2 || res[0] == nil {
		return nil, nil, errorx.InvalidTokenError
	}
	uid, err := strconv.ParseUint(res[0].(string), 10, 64)
	if err != nil {
		return nil, nil, errors.WithStack(err)
	}
	var sealed []byte
	if v, ok := res[1].(string); ok {
		sealed = []byte(v)
	}
	a, err := s.admins.FindByID(s.db(ctx), uid)
	if err != nil {
		return nil, nil, err
	}
	if a == nil || a.Status != entity.StatusActive {
		return nil, nil, errorx.InvalidTokenError
	}
	return a, sealed, nil
}

// LoginMFA completes a login with the TOTP code.
func (s *Service) LoginMFA(ctx context.Context, mfaToken, code string, meta model.ClientMeta) (*model.Session, error) {
	key := loginKey("mfa", mfaToken)
	a, _, err := s.step(ctx, key)
	if err != nil {
		return nil, err
	}
	if !a.TotpEnabled {
		return nil, errorx.InvalidTokenError
	}
	if err := s.mfa.VerifySealed(ctx, a.ID, a.TotpSecretEnc, code); err != nil {
		return nil, err
	}
	s.redis().Del(ctx, key)
	return s.complete(ctx, a, meta, nil)
}

// EnrollTOTP completes a first login: the code proves the admin's
// authenticator holds the secret from Login, which is then kept.
func (s *Service) EnrollTOTP(ctx context.Context, enrollToken, code string, meta model.ClientMeta) (*model.Session, error) {
	key := loginKey("enroll", enrollToken)
	a, sealed, err := s.step(ctx, key)
	if err != nil {
		return nil, err
	}
	if a.TotpEnabled || sealed == nil {
		return nil, errorx.InvalidTokenError
	}
	if err := s.mfa.VerifySealed(ctx, a.ID, sealed, code); err != nil {
		return nil, err
	}
	s.redis().Del(ctx, key)
	return s.complete(ctx, a, meta, map[string]any{"totp_secret_enc": sealed, "totp_enabled": true})
}

// complete records the login (and the enrolled secret) and issues a session.
func (s *Service) complete(ctx context.Context, a *entity.AdminUser, meta model.ClientMeta, extra map[string]any) (*model.Session, error) {
	var out *model.Session
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		values := map[string]any{"last_login_at": now, "failed_login_count": 0, "locked_until": nil}
		for k, v := range extra {
			values[k] = v
		}
		if extra != nil {
			// enrolling: only while TOTP is still off (no double enrollment)
			res := tx.Model(&entity.AdminUser{}).Where("id = ? AND totp_enabled = ?", a.ID, false).Updates(values)
			if res.Error != nil {
				return errors.WithStack(res.Error)
			}
			if res.RowsAffected != 1 {
				return errorx.InvalidTokenError
			}
			a.TotpEnabled = true
		} else if err := s.admins.Update(tx, a.ID, values); err != nil {
			return err
		}
		a.LastLoginAt = &now
		if err := s.audit.Record(tx, audit.Entry{AdminID: a.ID, Action: audit.ActionLogin, TargetType: audit.TargetAdmin,
			TargetID: strconv.FormatUint(a.ID, 10), IP: meta.IP}); err != nil {
			return err
		}
		var err error
		out, _, err = s.Issue(ctx, tx, a, meta, "")
		return err
	})
	return out, err
}

func hashToken(raw string) []byte { return security.SHA256(raw) }

// Issue creates a refresh token (in familyID, or a new family) and an access
// token for a, inside tx.
func (s *Service) Issue(ctx context.Context, tx *gorm.DB, a *entity.AdminUser, meta model.ClientMeta, familyID string) (*model.Session, uint64, error) {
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
	row := &entity.AdminRefreshToken{AdminID: a.ID, FamilyID: familyID, TokenHash: hashToken(raw),
		ExpiresAt: time.Now().Add(s.cfg.RefreshTTL), UserAgent: meta.UserAgent, IP: meta.IP, CreatedAt: time.Now()}
	if err := s.tokens.Create(tx, row); err != nil {
		return nil, 0, err
	}
	sub := strconv.FormatUint(a.ID, 10)
	if err := s.versions.SetVersion(ctx, sub, a.TokenVersion); err != nil {
		return nil, 0, err
	}
	access, _, err := s.issuer.Issue(sub, a.TokenVersion)
	if err != nil {
		return nil, 0, err
	}
	return &model.Session{AccessToken: access, TokenType: "Bearer", ExpiresIn: int64(s.issuer.TTL().Seconds()),
		Admin: model.NewAdminView(a).WithLimits(a.Role, s.cfg.AdjustLimit, s.cfg.ApprovalThreshold), RefreshToken: raw}, row.ID, nil
}

// Refresh rotates a refresh token. Presenting one that was already rotated
// or revoked is treated as theft: its whole family is revoked.
func (s *Service) Refresh(ctx context.Context, raw string, meta model.ClientMeta) (*model.Session, error) {
	var out *model.Session
	var reused bool
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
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
		a, err := s.admins.FindByID(tx, t.AdminID)
		if err != nil {
			return err
		}
		if a == nil || a.Status != entity.StatusActive || !a.TotpEnabled {
			return errorx.InvalidTokenError
		}
		var newID uint64
		out, newID, err = s.Issue(ctx, tx, a, meta, t.FamilyID)
		if err != nil {
			return err
		}
		return s.tokens.MarkReplaced(tx, t.ID, newID, now)
	})
	if err != nil {
		return nil, err
	}
	if reused {
		s.logger.Warn("admin refresh token reuse detected; family revoked", zap.String("ip", meta.IP))
		return nil, errorx.InvalidTokenError
	}
	return out, nil
}

// Logout revokes the family of the refresh token. Unknown tokens are ignored.
func (s *Service) Logout(ctx context.Context, raw string) error {
	sess := s.db(ctx)
	t, err := s.tokens.FindByHash(sess, hashToken(raw))
	if err != nil || t == nil {
		return err
	}
	return s.tokens.RevokeFamily(sess, t.FamilyID, time.Now())
}

// RevokeAll ends every session of an admin, inside tx: the token version
// goes up (access tokens) and the refresh tokens are revoked. Call
// PublishVersion once tx commits.
func (s *Service) RevokeAll(tx *gorm.DB, adminID uint64) (uint32, error) {
	tv, err := s.admins.IncrementTokenVersion(tx, adminID)
	if err != nil {
		return 0, err
	}
	return tv, s.tokens.RevokeAllForAdmin(tx, adminID, time.Now())
}

// PublishVersion makes a bumped token version effective for access tokens.
func (s *Service) PublishVersion(ctx context.Context, adminID uint64, tv uint32) error {
	return s.versions.SetVersion(ctx, strconv.FormatUint(adminID, 10), tv)
}
