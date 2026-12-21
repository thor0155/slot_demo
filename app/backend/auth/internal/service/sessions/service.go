// Package sessions implements login (password, then TOTP when enabled) with
// failure counting and temporary account locks.
package sessions

import (
	"context"
	"strconv"
	"time"

	"slotdemo/auth/internal/config"
	"slotdemo/auth/internal/dao/loginlogd"
	"slotdemo/auth/internal/dao/userd"
	"slotdemo/auth/internal/model"
	"slotdemo/auth/internal/model/entity"
	"slotdemo/auth/internal/service/accounts"
	"slotdemo/auth/internal/service/infra"
	"slotdemo/auth/internal/service/mfa"
	"slotdemo/auth/internal/service/recovery"
	"slotdemo/auth/internal/service/tokens"
	"slotdemo/auth/internal/service/totpreset"
	"slotdemo/pkg/apierr"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/redis/go-redis/v9"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/security"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService)

type Service struct {
	cfg      *config.Config
	mysql    db.MysqlDB
	redis    func() redis.UniversalClient
	users    userd.UserDao
	logs     loginlogd.LoginLogDao
	tokens   *tokens.Service
	mfa      *mfa.Guard
	recovery *recovery.Service
	resets   *totpreset.Service
	logger   *zap.Logger
}

func NewService(cfg *config.Config, mysql db.MysqlDB, rdb db.RedisDB, users userd.UserDao, logs loginlogd.LoginLogDao,
	tokenSvc *tokens.Service, guard *mfa.Guard, recoverySvc *recovery.Service, resets *totpreset.Service, logger *zap.Logger) *Service {
	return &Service{cfg: cfg, mysql: mysql, redis: rdb.Client, users: users, logs: logs, tokens: tokenSvc, mfa: guard,
		recovery: recoverySvc, resets: resets, logger: logger.Named("sessions")}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

func mfaKey(token string) string { return infra.RedisPrefix + "mfa:" + token }

func (s *Service) log(ctx context.Context, u *entity.User, meta model.ClientMeta, result string) {
	l := &entity.LoginLog{UserID: u.ID, IP: meta.IP, UserAgent: meta.UserAgent, Result: result}
	if err := s.logs.Create(s.db(ctx), l); err != nil {
		s.logger.Error("write login log", zap.Error(err))
	}
}

// Login checks the password. With TOTP enabled it returns a short-lived
// mfa_token for LoginMFA instead of tokens, and when a TOTP reset of the
// player's own is pending, when it takes effect; once that is due, this
// sign-in turns TOTP off (package totpreset) and needs no second step.
func (s *Service) Login(ctx context.Context, email, password string, meta model.ClientMeta) (*model.LoginResult, error) {
	email, err := accounts.NormalizeEmail(email)
	if err != nil {
		return nil, apierr.InvalidCredentialsError
	}
	u, err := s.users.FindByEmail(s.db(ctx), email)
	if err != nil {
		return nil, err
	}
	if u == nil {
		security.BurnPasswordCheck(password)
		return nil, apierr.InvalidCredentialsError
	}
	if u.LockedUntil != nil && time.Now().Before(*u.LockedUntil) {
		// Answer exactly like an unknown email (same error, same Argon2id
		// cost), so a lockout cannot reveal that the email is registered.
		// The real reason goes to the login log only.
		security.BurnPasswordCheck(password)
		s.log(ctx, u, meta, entity.LoginResultLocked)
		return nil, apierr.InvalidCredentialsError
	}
	ok, err := security.VerifyPassword(u.PasswordHash, password)
	if err != nil {
		return nil, err
	}
	if !ok {
		s.log(ctx, u, meta, entity.LoginResultBadPassword)
		if err := s.recordFailure(ctx, u.ID); err != nil {
			return nil, err
		}
		return nil, apierr.InvalidCredentialsError
	}
	switch u.Status {
	case entity.UserStatusPending:
		return nil, apierr.EmailNotVerifiedError
	case entity.UserStatusBanned:
		return nil, apierr.AccountBannedError
	}

	u, reset, err := s.resets.CompleteDue(ctx, u, meta)
	if err != nil {
		return nil, err
	}
	if reset {
		// logged as totp_reset with the reset itself
		pair, err := s.complete(ctx, u, meta, "", nil)
		if err != nil {
			return nil, err
		}
		return &model.LoginResult{Tokens: pair, TotpReset: true}, nil
	}
	if u.TotpEnabled {
		due, err := s.resets.DueAt(ctx, u.ID)
		if err != nil {
			return nil, err
		}
		token, err := security.RandomToken(32)
		if err != nil {
			return nil, err
		}
		key := mfaKey(token)
		pipe := s.redis().TxPipeline()
		pipe.HSet(ctx, key, "uid", u.ID, "n", 0)
		pipe.Expire(ctx, key, s.cfg.MfaTokenTTL)
		if _, err := pipe.Exec(ctx); err != nil {
			return nil, errors.WithStack(err)
		}
		return &model.LoginResult{MfaRequired: true, MfaToken: token, TotpResetDueAt: due}, nil
	}
	pair, err := s.complete(ctx, u, meta, entity.LoginResultSuccess, nil)
	if err != nil {
		return nil, err
	}
	return &model.LoginResult{Tokens: pair}, nil
}

// recordFailure counts a bad password and locks the account at the limit.
func (s *Service) recordFailure(ctx context.Context, userID uint64) error {
	return s.db(ctx).Transaction(func(tx *gorm.DB) error {
		u, err := s.users.FindByIDForUpdate(tx, userID)
		if err != nil || u == nil {
			return err
		}
		n := u.FailedLoginCount + 1
		values := map[string]any{"failed_login_count": n}
		if n >= s.cfg.LoginMaxFailures {
			values["failed_login_count"] = 0
			values["locked_until"] = time.Now().Add(s.cfg.LockDuration)
		}
		return s.users.Update(tx, userID, values)
	})
}

// mfaScript counts the attempt and returns the user id, or "" when the token
// is unknown or out of attempts (then it is deleted).
var mfaScript = redis.NewScript(`
if redis.call("EXISTS", KEYS[1]) == 0 then return "" end
local n = redis.call("HINCRBY", KEYS[1], "n", 1)
if n > tonumber(ARGV[1]) then redis.call("DEL", KEYS[1]) return "" end
return redis.call("HGET", KEYS[1], "uid")`)

// mfaUser is the player of a sign-in waiting for its second step, counting
// the call as an attempt of mfaToken (an unknown token, one out of attempts
// or a player no longer able to sign in with TOTP is InvalidToken).
func (s *Service) mfaUser(ctx context.Context, mfaToken string) (*entity.User, error) {
	uidStr, err := mfaScript.Run(ctx, s.redis(), []string{mfaKey(mfaToken)}, s.cfg.MaxCodeAttempts).Text()
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if uidStr == "" {
		return nil, errorx.InvalidTokenError
	}
	uid, err := strconv.ParseUint(uidStr, 10, 64)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	u, err := s.users.FindByID(s.db(ctx), uid)
	if err != nil {
		return nil, err
	}
	if u == nil || u.Status != entity.UserStatusActive || !u.TotpEnabled {
		return nil, errorx.InvalidTokenError
	}
	return u, nil
}

// RequestTOTPReset asks, at the second step of a sign-in, to turn the
// player's TOTP off after the wait (package totpreset), for a player with
// no authenticator and no recovery code. The mfa_token stays usable.
func (s *Service) RequestTOTPReset(ctx context.Context, mfaToken string, meta model.ClientMeta) (*model.TotpResetPending, error) {
	u, err := s.mfaUser(ctx, mfaToken)
	if err != nil {
		return nil, err
	}
	return s.resets.Request(ctx, u.ID, meta)
}

// LoginMFA ends a login with a TOTP code or, when the authenticator is lost,
// a recovery code (exactly one of them). A recovery-code login is logged as
// such and mailed to the player, and its pair carries the re-enroll window
// (package recovery); the code is spent in the transaction that
// writes the login log and issues the tokens, so it is not lost to an error.
func (s *Service) LoginMFA(ctx context.Context, mfaToken, code, recoveryCode string, meta model.ClientMeta) (*model.TokenPair, error) {
	key := mfaKey(mfaToken)
	u, err := s.mfaUser(ctx, mfaToken)
	if err != nil {
		return nil, err
	}
	if recoveryCode == "" {
		if err := s.mfa.VerifySealed(ctx, u.ID, u.TotpSecretEnc, code); err != nil {
			s.log(ctx, u, meta, entity.LoginResultMfaFailed)
			return nil, err
		}
		s.redis().Del(ctx, key)
		return s.complete(ctx, u, meta, entity.LoginResultSuccess, nil)
	}
	wrong := false
	pair, err := s.complete(ctx, u, meta, entity.LoginResultRecoveryCode, func(tx *gorm.DB) error {
		err := s.recovery.Use(ctx, tx, u, recoveryCode)
		wrong = err != nil
		return err
	})
	if err != nil {
		if wrong {
			s.log(ctx, u, meta, entity.LoginResultMfaFailed)
		}
		return nil, err
	}
	s.redis().Del(ctx, key)
	if pair.Reenroll, err = s.recovery.OpenReenroll(ctx, u.ID); err != nil {
		// signed in all the same; only replacing the authenticator waits
		s.logger.Warn("open totp re-enroll", zap.Uint64("user_id", u.ID), zap.Error(err))
	}
	s.recovery.Notify(ctx, u, false)
	return pair, nil
}

// complete signs u in: the login log with result (none when result is "",
// logged already) and a token pair, in one transaction, after spend (when
// not nil) in the same transaction.
func (s *Service) complete(ctx context.Context, u *entity.User, meta model.ClientMeta, result string, spend func(tx *gorm.DB) error) (*model.TokenPair, error) {
	var pair *model.TokenPair
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		if spend != nil {
			if err := spend(tx); err != nil {
				return err
			}
		}
		now := time.Now()
		u.LastLoginAt, u.LastLoginIP = &now, meta.IP
		if err := s.users.Update(tx, u.ID, map[string]any{
			"last_login_at": now, "last_login_ip": meta.IP, "failed_login_count": 0, "locked_until": nil,
		}); err != nil {
			return err
		}
		if result != "" {
			if err := s.logs.Create(tx, &entity.LoginLog{UserID: u.ID, IP: meta.IP, UserAgent: meta.UserAgent, Result: result}); err != nil {
				return err
			}
		}
		var err error
		pair, err = s.tokens.Issue(ctx, tx, u, meta)
		return err
	})
	return pair, err
}

func (s *Service) Refresh(ctx context.Context, refreshToken string, meta model.ClientMeta) (*model.TokenPair, error) {
	return s.tokens.Refresh(ctx, refreshToken, meta)
}

func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	return s.tokens.Logout(ctx, refreshToken)
}
