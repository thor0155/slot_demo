// Package accounts implements registration, email verification, password
// reset, profile and TOTP management for players.
package accounts

import (
	"context"
	"strconv"
	"time"

	"slotdemo/auth/internal/config"
	"slotdemo/auth/internal/dao/loginlogd"
	"slotdemo/auth/internal/dao/userd"
	"slotdemo/auth/internal/model"
	"slotdemo/auth/internal/model/entity"
	"slotdemo/auth/internal/service/infra"
	"slotdemo/auth/internal/service/mails"
	"slotdemo/auth/internal/service/mfa"
	"slotdemo/auth/internal/service/recovery"
	"slotdemo/auth/internal/service/tokens"
	"slotdemo/auth/internal/service/totpreset"
	"slotdemo/pkg/apierr"

	"github.com/cockroachdb/errors"
	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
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
	users    userd.UserDao
	logs     loginlogd.LoginLogDao
	codes    otp.Store
	mailer   mails.Sender
	tokens   *tokens.Service
	mfa      *mfa.Guard
	recovery *recovery.Service
	resets   *totpreset.Service
	logger   *zap.Logger
}

func NewService(cfg *config.Config, mysql db.MysqlDB, rdb db.RedisDB, users userd.UserDao, logs loginlogd.LoginLogDao,
	codeStore otp.Store, mailer mails.Sender, tokenSvc *tokens.Service, guard *mfa.Guard, recoverySvc *recovery.Service,
	resets *totpreset.Service, logger *zap.Logger) *Service {
	return &Service{cfg: cfg, mysql: mysql, redis: rdb.Client, users: users, logs: logs, codes: codeStore,
		mailer: mailer, tokens: tokenSvc, mfa: guard, recovery: recoverySvc, resets: resets, logger: logger.Named("accounts")}
}

// The purposes of the codes mailed to a player (otp.Store): a code of one
// never passes for the other.
const (
	purposeRegister = "register"
	purposeReset    = "reset"
)

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

// ------------------------------------------------------------------ registration

// Register creates or refreshes a pending account and mails a code, in
// lang, the language the player registers in and their mails are written
// in. An email that already has an account (active or banned) is refused
// with EmailTaken, so the player learns it at once and signs in instead;
// this tells anyone whether an email is registered, which registration's
// rate limit keeps slow (docs/09-security.md).
func (s *Service) Register(ctx context.Context, email, password, nickname, lang string) error {
	lang = mails.Lang(lang)
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	if nickname, err = NormalizeNickname(nickname); err != nil {
		return err
	}
	if err := CheckPassword(password); err != nil {
		return err
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return err
	}

	sess := s.db(ctx)
	u, err := s.users.FindByEmail(sess, email)
	if err != nil {
		return err
	}
	if u == nil {
		u = &entity.User{Email: email, PasswordHash: hash, Nickname: nickname, Lang: lang, Status: entity.UserStatusPending, TokenVersion: 1}
		if err := s.users.Create(sess, u); err != nil {
			if !isDuplicate(err) {
				return err
			}
			// registered concurrently: fall through as an existing account
			if u, err = s.users.FindByEmail(sess, email); err != nil || u == nil {
				return err
			}
		}
	} else if u.Status == entity.UserStatusPending {
		if err := s.users.Update(sess, u.ID, map[string]any{"password_hash": hash, "nickname": nickname, "lang": lang}); err != nil {
			return err
		}
		u.Lang = lang
	}

	if u.Status != entity.UserStatusPending {
		return errorx.Errorf(apierr.CodeEmailTaken, "email already registered")
	}
	return s.sendCode(ctx, purposeRegister, u)
}

func (s *Service) sendCode(ctx context.Context, p string, u *entity.User) error {
	email := u.Email
	ok, err := s.codes.TakeCooldown(ctx, p, email)
	if err != nil || !ok {
		return err // in cooldown: the previous code is still valid
	}
	code, err := s.codes.Issue(ctx, p, email)
	if err != nil {
		return err
	}
	if p == purposeReset {
		return s.mailer.SendResetCode(ctx, email, u.Lang, code, s.cfg.VerifyCodeTTL)
	}
	return s.mailer.SendVerifyCode(ctx, email, u.Lang, code, s.cfg.VerifyCodeTTL)
}

// ResendVerification mails a new code to a pending account; silent otherwise.
func (s *Service) ResendVerification(ctx context.Context, email string) error {
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	u, err := s.users.FindByEmail(s.db(ctx), email)
	if err != nil || u == nil || u.Status != entity.UserStatusPending {
		return err
	}
	return s.sendCode(ctx, purposeRegister, u)
}

// VerifyEmail activates a pending account and logs the player in.
//
// The password must match the account's current one. Re-registering a pending
// email replaces its password, so without this check whoever called
// /register last could have the mailbox owner activate an account with a
// password the owner never chose. A wrong password counts as a failed attempt
// on the code but does not use it up.
func (s *Service) VerifyEmail(ctx context.Context, email, password, code string, meta model.ClientMeta) (*model.TokenPair, error) {
	email, err := NormalizeEmail(email)
	if err != nil {
		return nil, err
	}
	if err := s.codes.Check(ctx, purposeRegister, email, code); err != nil {
		return nil, err
	}
	var pair *model.TokenPair
	err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
		u, err := s.users.FindByEmailForUpdate(tx, email)
		if err != nil {
			return err
		}
		if u == nil || u.Status != entity.UserStatusPending {
			return apierr.InvalidOTPError
		}
		ok, err := security.VerifyPassword(u.PasswordHash, password)
		if err != nil {
			return err
		}
		if !ok {
			return apierr.InvalidOTPError
		}
		if err := s.codes.Consume(ctx, purposeRegister, email); err != nil {
			return err
		}
		now := time.Now()
		u.Status, u.LastLoginAt, u.LastLoginIP = entity.UserStatusActive, &now, meta.IP
		if err := s.users.Update(tx, u.ID, map[string]any{"status": u.Status, "last_login_at": now, "last_login_ip": meta.IP}); err != nil {
			return err
		}
		if err := s.logs.Create(tx, &entity.LoginLog{UserID: u.ID, IP: meta.IP, UserAgent: meta.UserAgent, Result: entity.LoginResultSuccess}); err != nil {
			return err
		}
		pair, err = s.tokens.Issue(ctx, tx, u, meta)
		return err
	})
	return pair, err
}

// ------------------------------------------------------------------ password reset

// ForgotPassword mails a reset code to an active account; silent otherwise.
func (s *Service) ForgotPassword(ctx context.Context, email string) error {
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	u, err := s.users.FindByEmail(s.db(ctx), email)
	if err != nil || u == nil || u.Status != entity.UserStatusActive {
		return err
	}
	return s.sendCode(ctx, purposeReset, u)
}

// ResetPassword sets a new password and revokes every session of the account.
func (s *Service) ResetPassword(ctx context.Context, email, code, newPassword string) error {
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	if err := CheckPassword(newPassword); err != nil {
		return err
	}
	if err := s.codes.Verify(ctx, purposeReset, email, code); err != nil {
		return err
	}
	hash, err := security.HashPassword(newPassword)
	if err != nil {
		return err
	}
	var user *entity.User
	var tv uint32
	cancelled := false
	err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
		u, err := s.users.FindByEmail(tx, email)
		if err != nil {
			return err
		}
		if u == nil {
			return apierr.InvalidOTPError
		}
		user = u
		if err := s.users.Update(tx, u.ID, map[string]any{"password_hash": hash, "failed_login_count": 0, "locked_until": nil}); err != nil {
			return err
		}
		// the owner taking the account back: a pending TOTP reset goes
		if cancelled, err = s.resets.End(tx, u.ID); err != nil {
			return err
		}
		tv, err = s.tokens.RevokeAll(tx, u.ID)
		return err
	})
	if err != nil {
		return err
	}
	if cancelled {
		s.resets.NotifyCancelled(ctx, user)
	}
	return s.tokens.PublishVersion(ctx, user.ID, tv)
}

// ------------------------------------------------------------------ profile

func (s *Service) mustUser(ctx context.Context, userID uint64) (*entity.User, error) {
	u, err := s.users.FindByID(s.db(ctx), userID)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, errorx.UnauthorizedError
	}
	return u, nil
}

// Me is the player's own view, with the recovery codes left while TOTP is on.
func (s *Service) Me(ctx context.Context, userID uint64) (*model.UserView, error) {
	u, err := s.mustUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	v := model.NewUserView(u)
	if u.TotpEnabled {
		left, err := s.recovery.Left(ctx, userID)
		if err != nil {
			return nil, err
		}
		v.RecoveryCodesLeft = &left
		if v.TotpResetDueAt, err = s.resets.DueAt(ctx, userID); err != nil {
			return nil, err
		}
	}
	return v, nil
}

// CancelTOTPReset cancels the player's own pending TOTP reset, from any
// signed-in session, and mails the player; with none pending it is a
// Conflict.
func (s *Service) CancelTOTPReset(ctx context.Context, userID uint64) (*model.UserView, error) {
	u, err := s.mustUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if err := s.resets.Cancel(ctx, u); err != nil {
		return nil, err
	}
	return s.Me(ctx, userID)
}

// UpdateMe changes what the player sent: their nickname, the language of
// their mails, or both.
func (s *Service) UpdateMe(ctx context.Context, userID uint64, nickname, lang *string) (*model.UserView, error) {
	fields := map[string]any{}
	if nickname != nil {
		n, err := NormalizeNickname(*nickname)
		if err != nil {
			return nil, err
		}
		fields["nickname"] = n
	}
	if lang != nil {
		// the request checks it too, but not an empty one sent with a nickname
		if *lang != mails.English && *lang != mails.TraditionalChinese {
			return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "lang must be en or zh-TW")
		}
		fields["lang"] = *lang
	}
	if len(fields) > 0 {
		if err := s.users.Update(s.db(ctx), userID, fields); err != nil {
			return nil, err
		}
	}
	return s.Me(ctx, userID)
}

// ChangePassword requires the current password, signs out every other session
// and returns a fresh token pair for the caller.
func (s *Service) ChangePassword(ctx context.Context, userID uint64, oldPassword, newPassword string, meta model.ClientMeta) (*model.TokenPair, error) {
	u, err := s.mustUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if ok, err := security.VerifyPassword(u.PasswordHash, oldPassword); err != nil || !ok {
		return nil, apierr.InvalidPasswordError
	}
	if err := CheckPassword(newPassword); err != nil {
		return nil, err
	}
	hash, err := security.HashPassword(newPassword)
	if err != nil {
		return nil, err
	}
	var pair *model.TokenPair
	cancelled := false
	err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.users.Update(tx, u.ID, map[string]any{"password_hash": hash}); err != nil {
			return err
		}
		var err error
		if cancelled, err = s.resets.End(tx, u.ID); err != nil {
			return err
		}
		tv, err := s.tokens.RevokeAll(tx, u.ID)
		if err != nil {
			return err
		}
		u.TokenVersion = tv
		pair, err = s.tokens.Issue(ctx, tx, u, meta) // also publishes the new version
		return err
	})
	if err == nil && cancelled {
		s.resets.NotifyCancelled(ctx, u)
	}
	return pair, err
}

// ------------------------------------------------------------------ TOTP

func totpSetupKey(userID uint64) string {
	return infra.RedisPrefix + "totp_setup:" + strconv.FormatUint(userID, 10)
}

// SetupTOTP creates a pending secret (10 minutes) that EnableTOTP confirms.
// SetupTOTP starts a TOTP setup: while TOTP is off, or with the reenroll
// token of a recovery-code sign-in (see canEnroll).
func (s *Service) SetupTOTP(ctx context.Context, userID uint64, reenroll string) (*model.TOTPSetup, error) {
	u, err := s.mustUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if err := s.canEnroll(ctx, u, reenroll); err != nil {
		return nil, err
	}
	secret, err := otp.NewTOTPSecret()
	if err != nil {
		return nil, err
	}
	uri, err := otp.TOTPURI(s.cfg.TOTPIssuer, u.Email, secret)
	if err != nil {
		return nil, err
	}
	sealed, err := s.mfa.Seal(secret)
	if err != nil {
		return nil, err
	}
	if err := s.redis().Set(ctx, totpSetupKey(userID), sealed, 10*time.Minute).Err(); err != nil {
		return nil, errors.WithStack(err)
	}
	return &model.TOTPSetup{Secret: secret, OtpauthURI: uri}, nil
}

// canEnroll allows a TOTP setup: while TOTP is off, or, to replace a lost
// authenticator, with the token of the re-enroll window that a sign-in by
// recovery code opened (only that client has it).
func (s *Service) canEnroll(ctx context.Context, u *entity.User, reenroll string) error {
	if !u.TotpEnabled {
		return nil
	}
	ok, err := s.recovery.InReenroll(ctx, u.ID, reenroll)
	if err != nil {
		return err
	}
	if !ok {
		return errorx.Errorf(errorx.ErrorCodeConflict, "totp already enabled")
	}
	return nil
}

// EnableTOTP confirms the pending secret with a code and issues a new set of
// recovery codes, returned this once. In the re-enroll window it replaces
// the lost authenticator: the old secret and codes stop working only now,
// so a setup left unfinished changes nothing.
func (s *Service) EnableTOTP(ctx context.Context, userID uint64, code, reenroll string) (*model.TOTPRecovery, error) {
	u, err := s.mustUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if err := s.canEnroll(ctx, u, reenroll); err != nil {
		return nil, err
	}
	sealed, err := s.redis().Get(ctx, totpSetupKey(userID)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, errorx.Errorf(errorx.ErrorCodeConflict, "no pending totp setup")
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if err := s.mfa.VerifySealed(ctx, userID, sealed, code); err != nil {
		return nil, err
	}
	var codes []string
	err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.users.Update(tx, userID, map[string]any{"totp_secret_enc": sealed, "totp_enabled": true}); err != nil {
			return err
		}
		// a new authenticator: a pending reset of the old one is moot
		if _, err := s.resets.End(tx, userID); err != nil {
			return err
		}
		var err error
		codes, err = s.recovery.Issue(tx, userID)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.redis().Del(ctx, totpSetupKey(userID))
	if u.TotpEnabled {
		s.recovery.CloseReenroll(ctx, userID)
		s.recovery.NotifyReplaced(ctx, u)
	}
	return s.withCodes(ctx, userID, codes)
}

// DisableTOTP turns TOTP off with a TOTP code or, when the authenticator is
// lost, a recovery code (exactly one of them); the recovery codes go too.
func (s *Service) DisableTOTP(ctx context.Context, userID uint64, code, recoveryCode string) (*model.UserView, error) {
	u, err := s.mustUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !u.TotpEnabled {
		return nil, errorx.Errorf(errorx.ErrorCodeConflict, "totp not enabled")
	}
	if recoveryCode == "" {
		if err := s.mfa.VerifySealed(ctx, userID, u.TotpSecretEnc, code); err != nil {
			return nil, err
		}
	}
	err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
		// the code is spent with the change, or not at all
		if recoveryCode != "" {
			if err := s.recovery.Use(ctx, tx, u, recoveryCode); err != nil {
				return err
			}
		}
		if err := s.users.Update(tx, userID, map[string]any{"totp_secret_enc": nil, "totp_enabled": false}); err != nil {
			return err
		}
		if _, err := s.resets.End(tx, userID); err != nil {
			return err
		}
		return s.recovery.Clear(tx, userID)
	})
	if err != nil {
		return nil, err
	}
	s.recovery.CloseReenroll(ctx, userID)
	if recoveryCode != "" {
		s.recovery.Notify(ctx, u, true)
	}
	return s.Me(ctx, userID)
}

// NewRecoveryCodes replaces the player's recovery codes with a new set,
// after a TOTP code (not a recovery code: whoever holds only the old codes
// must not get new ones). It is returned this once.
func (s *Service) NewRecoveryCodes(ctx context.Context, userID uint64, code string) (*model.TOTPRecovery, error) {
	u, err := s.mustUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !u.TotpEnabled {
		return nil, errorx.Errorf(errorx.ErrorCodeConflict, "totp not enabled")
	}
	if err := s.mfa.VerifySealed(ctx, userID, u.TotpSecretEnc, code); err != nil {
		return nil, err
	}
	var codes []string
	err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		codes, err = s.recovery.Issue(tx, userID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.withCodes(ctx, userID, codes)
}

func (s *Service) withCodes(ctx context.Context, userID uint64, codes []string) (*model.TOTPRecovery, error) {
	v, err := s.Me(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &model.TOTPRecovery{UserView: v, RecoveryCodes: codes}, nil
}

// ------------------------------------------------------------------ helpers

func isDuplicate(err error) bool {
	var me *mysqldriver.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}
