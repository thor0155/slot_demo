// Package members serves the internal member-management API used by admin.
package members

import (
	"context"

	"slotdemo/auth/internal/dao/loginlogd"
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

type Service struct {
	mysql    db.MysqlDB
	users    userd.UserDao
	logs     loginlogd.LoginLogDao
	tokens   *tokens.Service
	recovery Recovery
}

func NewService(mysql db.MysqlDB, users userd.UserDao, logs loginlogd.LoginLogDao, tokenSvc *tokens.Service, rec Recovery) *Service {
	return &Service{mysql: mysql, users: users, logs: logs, tokens: tokenSvc, recovery: rec}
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
func (s *Service) ResetTOTP(ctx context.Context, id uint64) (*model.UserView, error) {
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
		tv, err = s.tokens.RevokeAll(tx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := s.tokens.PublishVersion(ctx, id, tv); err != nil {
		return nil, err
	}
	s.recovery.CloseReenroll(ctx, id)
	s.recovery.NotifyReset(ctx, u)
	after, err := s.users.FindByID(s.db(ctx), id)
	if err != nil {
		return nil, err
	}
	return model.NewUserView(after), nil
}
