// Package totpreset is a player's own TOTP reset, for a player with no
// authenticator and no recovery code: asked for on the sign-in page after
// the password, it waits (auth.totpResetWait, 72 hours) so the player sees
// the mail and, if it was not them, cancels it from any signed-in session.
// It takes effect at the first password sign-in after the wait; no job runs
// it, so a request nobody signs in for never changes anything.
package totpreset

import (
	"context"
	"time"

	"slotdemo/auth/internal/config"
	"slotdemo/auth/internal/dao/loginlogd"
	"slotdemo/auth/internal/dao/resetd"
	"slotdemo/auth/internal/dao/userd"
	"slotdemo/auth/internal/model"
	"slotdemo/auth/internal/model/entity"
	"slotdemo/auth/internal/service/mails"
	"slotdemo/auth/internal/service/tokens"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService)

// Recovery is what a reset needs of the recovery codes (recovery.Service,
// bound in the service wire set).
type Recovery interface {
	Clear(tx *gorm.DB, userID uint64) error
	CloseReenroll(ctx context.Context, userID uint64)
}

// afterCommit bounds the sign-out after a reset commits; the mail is bounded
// by the mailer.
const afterCommit = 5 * time.Second

type Service struct {
	cfg      *config.Config
	mysql    db.MysqlDB
	users    userd.UserDao
	requests resetd.TotpResetRequestDao
	logs     loginlogd.LoginLogDao
	tokens   *tokens.Service
	recovery Recovery
	mailer   mails.Sender
	logger   *zap.Logger
	now      func() time.Time
}

func NewService(cfg *config.Config, mysql db.MysqlDB, users userd.UserDao, requests resetd.TotpResetRequestDao,
	logs loginlogd.LoginLogDao, tokenSvc *tokens.Service, rec Recovery, mailer mails.Sender, logger *zap.Logger) *Service {
	return &Service{cfg: cfg, mysql: mysql, users: users, requests: requests, logs: logs, tokens: tokenSvc, recovery: rec,
		mailer: mailer, logger: logger.Named("totpreset"), now: time.Now}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

// Request asks to turn the player's TOTP off after the wait and mails the
// player. A pending request is answered as it is: asking again neither
// moves its time nor mails again.
func (s *Service) Request(ctx context.Context, userID uint64, meta model.ClientMeta) (*model.TotpResetPending, error) {
	var r *entity.TotpResetRequest
	var u *entity.User
	created := false
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		// the player's row serialises requests: one pending at a time
		if u, err = s.users.FindByIDForUpdate(tx, userID); err != nil {
			return err
		}
		if u == nil || !u.TotpEnabled {
			return errorx.InvalidTokenError
		}
		if r, err = s.requests.Pending(tx, userID); err != nil || r != nil {
			return err
		}
		now := s.now()
		// whole seconds, as MySQL keeps it (it rounds a fraction): the time
		// answered and mailed is the one stored and compared
		due := now.Add(s.cfg.TOTPResetWait).Truncate(time.Second)
		r = &entity.TotpResetRequest{UserID: userID, Status: entity.TotpResetPending, DueAt: due,
			IP: meta.IP, CreatedAt: now, UpdatedAt: now}
		created = true
		return s.requests.Create(tx, r)
	})
	if err != nil {
		return nil, err
	}
	if created {
		if err := s.mailer.SendTOTPResetRequested(context.WithoutCancel(ctx), u.Email, u.Lang, r.DueAt, r.IP); err != nil {
			s.logger.Warn("mail totp reset requested", zap.Uint64("user_id", userID), zap.Error(err))
		}
	}
	return &model.TotpResetPending{DueAt: r.DueAt}, nil
}

// DueAt is when the player's pending request takes effect, or nil.
func (s *Service) DueAt(ctx context.Context, userID uint64) (*time.Time, error) {
	r, err := s.requests.Pending(s.db(ctx), userID)
	if err != nil || r == nil {
		return nil, err
	}
	return &r.DueAt, nil
}

// Cancel ends the player's pending request, from a signed-in session, and
// mails the player; with none pending it is a Conflict.
func (s *Service) Cancel(ctx context.Context, u *entity.User) error {
	ok, err := s.requests.Close(s.db(ctx), u.ID, entity.TotpResetCancelled)
	if err != nil {
		return err
	}
	if !ok {
		return errorx.Errorf(errorx.ErrorCodeConflict, "no pending totp reset")
	}
	s.NotifyCancelled(ctx, u)
	return nil
}

// NotifyCancelled mails the player that the request was cancelled (also
// by a password change). A mail that fails is logged, not returned.
func (s *Service) NotifyCancelled(ctx context.Context, u *entity.User) {
	if err := s.mailer.SendTOTPResetCancelled(context.WithoutCancel(ctx), u.Email, u.Lang); err != nil {
		s.logger.Warn("mail totp reset cancelled", zap.Uint64("user_id", u.ID), zap.Error(err))
	}
}

// CompleteDue turns TOTP off if the player's pending request is due, at a
// sign-in whose password was right, as support does (package members): no
// secret, no codes, no re-enroll window, every token revoked; the player is
// mailed. The sign-in is logged as totp_reset in the same transaction, so
// whatever fails after the commit, the reset is on record. It answers the
// player as they are now and whether it did; once committed it answers
// true, even if publishing the token version failed (issuing the sign-in's
// tokens publishes it again).
func (s *Service) CompleteDue(ctx context.Context, u *entity.User, meta model.ClientMeta) (*entity.User, bool, error) {
	if !u.TotpEnabled {
		return u, false, nil
	}
	r, err := s.requests.Pending(s.db(ctx), u.ID)
	if err != nil || r == nil || s.now().Before(r.DueAt) {
		return u, false, err
	}
	var tv uint32
	done := false
	err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
		cur, err := s.users.FindByIDForUpdate(tx, u.ID)
		if err != nil || cur == nil || !cur.TotpEnabled {
			return err
		}
		// that request, still pending and due: not one cancelled since, nor a
		// newer one asked for after a cancel, nor one a sign-in at the same
		// moment finished
		if done, err = s.requests.Finish(tx, r.ID, s.now()); err != nil || !done {
			return err
		}
		if err := s.users.Update(tx, u.ID, map[string]any{"totp_secret_enc": nil, "totp_enabled": false}); err != nil {
			return err
		}
		if err := s.recovery.Clear(tx, u.ID); err != nil {
			return err
		}
		if err := s.logs.Create(tx, &entity.LoginLog{UserID: u.ID, IP: meta.IP, UserAgent: meta.UserAgent,
			Result: entity.LoginResultTotpReset}); err != nil {
			return err
		}
		tv, err = s.tokens.RevokeAll(tx, u.ID)
		return err
	})
	if err != nil || !done {
		return u, false, err
	}
	after := *u
	after.TotpEnabled, after.TotpSecretEnc, after.TokenVersion = false, nil, tv
	// the sign-out first, the mail last (see members.ResetTOTP)
	detached := context.WithoutCancel(ctx)
	defer func() {
		if err := s.mailer.SendTOTPResetDone(detached, u.Email, u.Lang); err != nil {
			s.logger.Warn("mail totp reset done", zap.Uint64("user_id", u.ID), zap.Error(err))
		}
	}()
	pctx, cancel := context.WithTimeout(detached, afterCommit)
	defer cancel()
	if err := s.tokens.PublishVersion(pctx, u.ID, tv); err != nil {
		s.logger.Warn("publish token version after totp reset", zap.Uint64("user_id", u.ID), zap.Error(err))
	}
	s.recovery.CloseReenroll(pctx, u.ID)
	return &after, true, nil
}

// End closes the player's pending request in tx without a mail, when TOTP
// changes otherwise (turned on, off, replaced, or reset by support) or the
// password changes; it reports whether there was one.
func (s *Service) End(tx *gorm.DB, userID uint64) (bool, error) {
	return s.requests.Close(tx, userID, entity.TotpResetCancelled)
}
