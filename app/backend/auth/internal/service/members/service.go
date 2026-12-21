// Package members serves the internal member-management API used by admin.
package members

import (
	"context"
	"time"

	"slotdemo/auth/internal/dao/loginlogd"
	"slotdemo/auth/internal/dao/resetd"
	"slotdemo/auth/internal/dao/userd"
	"slotdemo/auth/internal/model"
	"slotdemo/auth/internal/model/entity"
	"slotdemo/auth/internal/service/tokens"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService)

// Recovery is what a TOTP reset needs of the recovery codes (recovery.Service,
// bound in the service wire set).
type Recovery interface {
	Clear(tx *gorm.DB, userID uint64) error
	CloseReenroll(ctx context.Context, userID uint64)
	NotifyReset(ctx context.Context, u *entity.User)
}

// afterCommit bounds the work after a reset commits (token version,
// window; the mail is bounded by the mailer). It runs without the caller's cancel: a caller that gave up must
// not leave a committed reset half done.
const afterCommit = 5 * time.Second

type Service struct {
	mysql    db.MysqlDB
	users    userd.UserDao
	logs     loginlogd.LoginLogDao
	tokens   *tokens.Service
	recovery Recovery
	resets   resetd.TotpResetDao
	requests resetd.TotpResetRequestDao
}

func NewService(mysql db.MysqlDB, users userd.UserDao, logs loginlogd.LoginLogDao, tokenSvc *tokens.Service, rec Recovery, resets resetd.TotpResetDao,
	requests resetd.TotpResetRequestDao) *Service {
	return &Service{mysql: mysql, users: users, logs: logs, tokens: tokenSvc, recovery: rec, resets: resets, requests: requests}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

func (s *Service) List(ctx context.Context, f userd.ListFilter) ([]*model.UserView, int64, error) {
	users, total, err := s.users.List(s.db(ctx), f)
	if err != nil {
		return nil, 0, err
	}
	views := make([]*model.UserView, len(users))
	for i, u := range users {
		views[i] = model.NewUserView(u)
	}
	return views, total, nil
}

func (s *Service) Get(ctx context.Context, id uint64) (*model.MemberDetail, error) {
	u, err := s.users.FindByID(s.db(ctx), id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, errorx.NotFoundError
	}
	logs, err := s.logs.ListByUser(s.db(ctx), id, 20)
	if err != nil {
		return nil, err
	}
	d := &model.MemberDetail{
		UserView:         model.NewUserView(u),
		LastLoginIP:      u.LastLoginIP,
		FailedLoginCount: u.FailedLoginCount,
		LockedUntil:      u.LockedUntil,
		RecentLogins:     make([]*model.LoginLogView, len(logs)),
	}
	for i, l := range logs {
		d.RecentLogins[i] = &model.LoginLogView{IP: l.IP, UserAgent: l.UserAgent, Result: l.Result, CreatedAt: l.CreatedAt}
	}
	return d, nil
}

// SetStatus bans or unbans a member. Banning revokes every token at once.
func (s *Service) SetStatus(ctx context.Context, id uint64, status string) (*model.UserView, error) {
	if status != entity.UserStatusActive && status != entity.UserStatusBanned {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "status must be active or banned")
	}
	var tv uint32
	var revoked bool
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		u, err := s.users.FindByIDForUpdate(tx, id)
		if err != nil {
			return err
		}
		if u == nil {
			return errorx.NotFoundError
		}
		switch u.Status {
		case status:
			return nil
		case entity.UserStatusPending:
			return errorx.Errorf(errorx.ErrorCodeConflict, "account is not verified yet")
		}
		if err := s.users.Update(tx, id, map[string]any{"status": status}); err != nil {
			return err
		}
		if status == entity.UserStatusBanned {
			revoked = true
			tv, err = s.tokens.RevokeAll(tx, id)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if revoked {
		if err := s.tokens.PublishVersion(ctx, id, tv); err != nil {
			return nil, err
		}
	}
	u, err := s.users.FindByID(s.db(ctx), id)
	if err != nil {
		return nil, err
	}
	return model.NewUserView(u), nil
}

// ResetTOTP turns a member's TOTP off for support (admin, after checking
// who the member is): no secret, no recovery codes, no re-enroll window,
// every token revoked, as a player who lost every factor but the password
// starts again from the password. The member is mailed.
//
// key makes a retry safe: admin records the reset after this answers, so a
// retry of a reset whose answer or record was lost must find it. The key is
// stored in the reset's transaction, so it exists exactly when the reset
// committed. A retry with it answers the member again (replayed) and
// publishes the token version again; it never resets again, even if the
// member has turned TOTP back on since. A request that loses a race with
// the same key (Conflict, or the key taken) finds the winner's key and
// replays too. After the commit the work runs without the caller's cancel,
// so a caller that gave up still gets the member signed out and mailed.
func (s *Service) ResetTOTP(ctx context.Context, id uint64, key string) (*model.UserView, bool, error) {
	if view, ok, err := s.replay(ctx, id, key); err != nil || ok {
		return view, ok, err
	}
	var u *entity.User
	var tv uint32
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		u, err = s.users.FindByIDForUpdate(tx, id)
		if err != nil {
			return err
		}
		if u == nil {
			return errorx.NotFoundError
		}
		if !u.TotpEnabled {
			return errorx.Errorf(errorx.ErrorCodeConflict, "totp not enabled")
		}
		if err := s.users.Update(tx, id, map[string]any{"totp_secret_enc": nil, "totp_enabled": false}); err != nil {
			return err
		}
		if err := s.recovery.Clear(tx, id); err != nil {
			return err
		}
		// the player's own pending reset is moot now
		if _, err := s.requests.Close(tx, id, entity.TotpResetCancelled); err != nil {
			return err
		}
		if tv, err = s.tokens.RevokeAll(tx, id); err != nil {
			return err
		}
		return s.resets.Create(tx, &entity.TotpReset{IdempotencyKey: key, UserID: id, CreatedAt: time.Now()})
	})
	if err != nil {
		if view, ok, rerr := s.replay(ctx, id, key); rerr != nil || ok {
			return view, ok, rerr
		}
		return nil, false, err
	}
	// the sign-out first, the mail last: a slow mail server must not keep
	// the member signed in, so the mail has its own context (the mailer
	// bounds it with SMTP_TIMEOUT) and runs even if the rest failed
	detached := context.WithoutCancel(ctx)
	defer s.recovery.NotifyReset(detached, u)
	pctx, cancel := context.WithTimeout(detached, afterCommit)
	defer cancel()
	if err := s.tokens.PublishVersion(pctx, id, tv); err != nil {
		return nil, false, err
	}
	s.recovery.CloseReenroll(pctx, id)
	after, err := s.users.FindByID(s.db(pctx), id)
	if err != nil {
		return nil, false, err
	}
	return model.NewUserView(after), false, nil
}

// replay answers a reset already made with key (ok), publishing the
// member's token version again in case that failed the first time.
func (s *Service) replay(ctx context.Context, id uint64, key string) (*model.UserView, bool, error) {
	r, err := s.resets.Find(s.db(ctx), key)
	if err != nil || r == nil {
		return nil, false, err
	}
	if r.UserID != id {
		return nil, false, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "idempotency key used for another member")
	}
	u, err := s.users.FindByID(s.db(ctx), id)
	if err != nil {
		return nil, false, err
	}
	if u == nil {
		return nil, false, errorx.NotFoundError
	}
	if err := s.tokens.PublishVersion(ctx, id, u.TokenVersion); err != nil {
		return nil, false, err
	}
	return model.NewUserView(u), true, nil
}
