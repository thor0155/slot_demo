// Package recovery issues and checks TOTP recovery codes: Count single-use
// codes a player gets on turning TOTP on, to sign in with or turn TOTP off
// with when the authenticator is lost. A code is 80 random bits in Crockford
// base32, shown as xxxx-xxxx-xxxx-xxxx; only its SHA-256 is stored, which is
// enough for that much randomness. Attempts count toward the TOTP failure
// limit (mfa.Guard), and using a code mails the player.
//
// A sign-in with a code opens the re-enroll window (TOTPReenrollWindow):
// for that long the player may set up a new authenticator in place of the
// lost one without a code from it, so one code is enough to get back in.
// The window belongs to that sign-in, not to the player: it comes with a
// token for that client only, so another session of the player (a token
// left on a shared computer, say) cannot use it to take the second factor.
package recovery

import (
	"context"
	"crypto/subtle"
	"encoding/base32"
	"strconv"
	"strings"
	"time"

	"slotdemo/auth/internal/config"
	"slotdemo/auth/internal/dao/recoveryd"
	"slotdemo/auth/internal/model"
	"slotdemo/auth/internal/model/entity"
	"slotdemo/auth/internal/service/infra"
	"slotdemo/auth/internal/service/mails"
	"slotdemo/auth/internal/service/mfa"
	"slotdemo/pkg/apierr"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/redis/go-redis/v9"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/security"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService)

// Count is the number of codes in a set.
const Count = 10

const (
	alphabet  = "0123456789abcdefghjkmnpqrstvwxyz" // Crockford: no i, l, o, u
	codeBytes = 10                                 // 80 bits, 16 characters
	codeLen   = 16
)

var encoding = base32.NewEncoding(alphabet).WithPadding(base32.NoPadding)

// New returns n fresh codes, grouped for reading, and the hashes to store.
func New(n int) ([]string, [][]byte, error) {
	codes := make([]string, n)
	hashes := make([][]byte, n)
	for i := range n {
		b, err := security.RandomBytes(codeBytes)
		if err != nil {
			return nil, nil, err
		}
		c := encoding.EncodeToString(b)
		codes[i] = c[0:4] + "-" + c[4:8] + "-" + c[8:12] + "-" + c[12:16]
		hashes[i] = Hash(c)
	}
	return codes, hashes, nil
}

// Normalize reads a code as a player may type it: any case, with or without
// dashes and spaces, O for 0 and I or L for 1. ok is false for anything that
// cannot be a code.
func Normalize(code string) (normal string, ok bool) {
	var b strings.Builder
	for _, r := range strings.ToLower(code) {
		switch r {
		case '-', ' ':
			continue
		case 'o':
			r = '0'
		case 'i', 'l':
			r = '1'
		}
		if !strings.ContainsRune(alphabet, r) {
			return "", false
		}
		b.WriteRune(r)
	}
	if b.Len() != codeLen {
		return "", false
	}
	return b.String(), true
}

// Hash is what is stored of a normalized code.
func Hash(normal string) []byte { return security.SHA256(normal) }

type Service struct {
	cfg    *config.Config
	mysql  db.MysqlDB
	redis  func() redis.UniversalClient
	codes  recoveryd.RecoveryCodeDao
	guard  *mfa.Guard
	mailer mails.Sender
	logger *zap.Logger
}

func NewService(cfg *config.Config, mysql db.MysqlDB, rdb db.RedisDB, codes recoveryd.RecoveryCodeDao, guard *mfa.Guard,
	mailer mails.Sender, logger *zap.Logger) *Service {
	return &Service{cfg: cfg, mysql: mysql, redis: rdb.Client, codes: codes, guard: guard, mailer: mailer, logger: logger.Named("recovery")}
}

func reenrollKey(userID uint64) string {
	return infra.RedisPrefix + "totp_reenroll:" + strconv.FormatUint(userID, 10)
}

// OpenReenroll starts the re-enroll window after a recovery-code sign-in
// and returns its token, for the client that signed in. Only the token's
// hash is kept; a later sign-in replaces it.
func (s *Service) OpenReenroll(ctx context.Context, userID uint64) (*model.Reenroll, error) {
	token, err := security.RandomToken(32)
	if err != nil {
		return nil, err
	}
	key := reenrollKey(userID)
	if err := s.redis().Set(ctx, key, security.SHA256(token), s.cfg.TOTPReenrollWindow).Err(); err != nil {
		return nil, errors.WithStack(err)
	}
	return &model.Reenroll{Token: token, Until: time.Now().Add(s.cfg.TOTPReenrollWindow).Truncate(time.Second)}, nil
}

// InReenroll reports whether token is the player's open re-enroll window.
func (s *Service) InReenroll(ctx context.Context, userID uint64, token string) (bool, error) {
	if token == "" {
		return false, nil
	}
	stored, err := s.redis().Get(ctx, reenrollKey(userID)).Bytes()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, errors.WithStack(err)
	}
	return subtle.ConstantTimeCompare(stored, security.SHA256(token)) == 1, nil
}

// CloseReenroll ends the window: the authenticator was replaced, or TOTP
// turned off.
func (s *Service) CloseReenroll(ctx context.Context, userID uint64) {
	if err := s.redis().Del(ctx, reenrollKey(userID)).Err(); err != nil {
		s.logger.Warn("close totp re-enroll", zap.Uint64("user_id", userID), zap.Error(err))
	}
}

// NotifyReplaced mails the player that the authenticator was replaced in
// the re-enroll window. A mail that fails is logged, not returned.
func (s *Service) NotifyReplaced(ctx context.Context, u *entity.User) {
	if err := s.mailer.SendTOTPReplaced(ctx, u.Email); err != nil {
		s.logger.Warn("mail totp replaced", zap.Uint64("user_id", u.ID), zap.Error(err))
	}
}

// resetKey marks a support reset by its idempotency key, for a retry.
func resetKey(key string) string { return infra.RedisPrefix + "totp_reset:" + key }

// resetKeyTTL is how long a retry of a support reset is recognised.
const resetKeyTTL = 24 * time.Hour

// ResetBy returns the member a support reset with key was made for.
func (s *Service) ResetBy(ctx context.Context, key string) (uint64, bool, error) {
	v, err := s.redis().Get(ctx, resetKey(key)).Uint64()
	if errors.Is(err, redis.Nil) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, errors.WithStack(err)
	}
	return v, true, nil
}

// MarkReset remembers a support reset by its key, before the reset runs.
func (s *Service) MarkReset(ctx context.Context, key string, userID uint64) error {
	return errors.WithStack(s.redis().Set(ctx, resetKey(key), userID, resetKeyTTL).Err())
}

// UnmarkReset forgets a key whose reset did not commit. A failure is
// logged: a retry with the key then finds TOTP still on and resets.
func (s *Service) UnmarkReset(ctx context.Context, key string) {
	if err := s.redis().Del(ctx, resetKey(key)).Err(); err != nil {
		s.logger.Warn("unmark totp reset", zap.Error(err))
	}
}

// NotifyReset mails the player that support turned TOTP off. A mail that
// fails is logged, not returned.
func (s *Service) NotifyReset(ctx context.Context, u *entity.User) {
	if err := s.mailer.SendTOTPReset(ctx, u.Email); err != nil {
		s.logger.Warn("mail totp reset", zap.Uint64("user_id", u.ID), zap.Error(err))
	}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

// Issue replaces the player's codes with a new set, in tx, and returns it:
// the only time the codes are shown.
func (s *Service) Issue(tx *gorm.DB, userID uint64) ([]string, error) {
	codes, hashes, err := New(Count)
	if err != nil {
		return nil, err
	}
	if err := s.codes.Replace(tx, userID, hashes); err != nil {
		return nil, err
	}
	return codes, nil
}

// Clear removes the player's codes, in tx (TOTP turned off).
func (s *Service) Clear(tx *gorm.DB, userID uint64) error { return s.codes.DeleteAll(tx, userID) }

// Left is the number of unused codes.
func (s *Service) Left(ctx context.Context, userID uint64) (int, error) {
	return s.codes.CountLeft(s.db(ctx), userID)
}

// Use spends one of u's codes in place of a TOTP code, in db (a transaction
// when the caller has more to change). A wrong, used or malformed code is
// apierr.InvalidOTPError and counts toward the TOTP failure limit. The
// caller tells the player with Notify once its change is done.
func (s *Service) Use(ctx context.Context, db *gorm.DB, u *entity.User, code string) error {
	return s.guard.Attempt(ctx, u.ID, func() error {
		normal, ok := Normalize(code)
		if !ok {
			return apierr.InvalidOTPError
		}
		used, err := s.codes.Use(db, u.ID, Hash(normal))
		if err != nil {
			return err
		}
		if !used {
			return apierr.InvalidOTPError
		}
		return nil
	})
}

// Notify mails the player that a recovery code was used, so a code used by
// someone else does not go unnoticed: to sign in, with the number of codes
// left, or to turn TOTP off. A mail that fails is logged, not returned.
func (s *Service) Notify(ctx context.Context, u *entity.User, totpOff bool) {
	left := -1
	if !totpOff {
		n, err := s.Left(ctx, u.ID)
		if err != nil {
			s.logger.Warn("count recovery codes", zap.Uint64("user_id", u.ID), zap.Error(err))
		} else {
			left = n
		}
	}
	if err := s.mailer.SendRecoveryCodeUsed(ctx, u.Email, left, totpOff); err != nil {
		s.logger.Warn("mail recovery code used", zap.Uint64("user_id", u.ID), zap.Error(err))
	}
}
