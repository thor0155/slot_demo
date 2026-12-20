// Package recovery issues and checks TOTP recovery codes: Count single-use
// codes a player gets on turning TOTP on, to sign in with or turn TOTP off
// with when the authenticator is lost. A code is 80 random bits in Crockford
// base32, shown as xxxx-xxxx-xxxx-xxxx; only its SHA-256 is stored, which is
// enough for that much randomness. Attempts count toward the TOTP failure
// limit (mfa.Guard), and using a code mails the player.
package recovery

import (
	"context"
	"encoding/base32"
	"strings"

	"slotdemo/auth/internal/dao/recoveryd"
	"slotdemo/auth/internal/model/entity"
	"slotdemo/auth/internal/service/mails"
	"slotdemo/auth/internal/service/mfa"
	"slotdemo/pkg/apierr"

	"github.com/google/wire"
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
	mysql  db.MysqlDB
	codes  recoveryd.RecoveryCodeDao
	guard  *mfa.Guard
	mailer mails.Sender
	logger *zap.Logger
}

func NewService(mysql db.MysqlDB, codes recoveryd.RecoveryCodeDao, guard *mfa.Guard, mailer mails.Sender, logger *zap.Logger) *Service {
	return &Service{mysql: mysql, codes: codes, guard: guard, mailer: mailer, logger: logger.Named("recovery")}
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
