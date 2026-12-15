// Package admins manages admin accounts: an admin's own account (me,
// password) and, for super admins, everyone's (create, role, status, TOTP
// reset). Every write is audited in the same transaction.
package admins

import (
	"context"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"slotdemo/admin/internal/dao/admind"
	"slotdemo/admin/internal/model"
	"slotdemo/admin/internal/model/entity"
	"slotdemo/admin/internal/service/audit"
	"slotdemo/admin/internal/service/rbac"
	"slotdemo/admin/internal/service/sessions"
	"slotdemo/pkg/apierr"

	"github.com/cockroachdb/errors"
	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/security"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService)

type Service struct {
	mysql    db.MysqlDB
	admins   admind.AdminDao
	sessions *sessions.Service
	audit    *audit.Service
	logger   *zap.Logger
}

func NewService(mysql db.MysqlDB, admins admind.AdminDao, sess *sessions.Service, auditSvc *audit.Service, logger *zap.Logger) *Service {
	return &Service{mysql: mysql, admins: admins, sessions: sess, audit: auditSvc, logger: logger.Named("admins")}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

func idOf(id uint64) string { return strconv.FormatUint(id, 10) }

// Actor is the admin making a change, and from where.
type Actor struct {
	Admin *entity.AdminUser
	IP    string
}

// ------------------------------------------------------------------ validation

// NormalizeEmail lowercases and validates a bare address.
func NormalizeEmail(s string) (string, error) {
	email := sessions.NormalizeEmail(s)
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || len(email) > 254 {
		return "", errorx.Errorf(errorx.ErrorCodeInvalidRequest, "invalid email")
	}
	return email, nil
}

// NormalizeName trims a display name of 2 to 32 characters.
func NormalizeName(s string) (string, error) {
	name := strings.TrimSpace(s)
	if n := utf8.RuneCountInString(name); n < 2 || n > 32 {
		return "", errorx.Errorf(errorx.ErrorCodeInvalidRequest, "name must be 2-32 characters")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", errorx.Errorf(errorx.ErrorCodeInvalidRequest, "name contains invalid characters")
		}
	}
	return name, nil
}

// CheckPassword applies the password policy.
func CheckPassword(pw string) error {
	if !security.ValidatePasswordPolicy(pw) {
		return errorx.Errorf(apierr.CodeWeakPassword, "password must be 8-128 characters with letters and digits")
	}
	return nil
}

func isDuplicate(err error) bool {
	var me *mysqldriver.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}

// ------------------------------------------------------------------ self

// Me returns the admin's own account.
func (s *Service) Me(ctx context.Context, id uint64) (*model.AdminView, error) {
	a, err := s.admins.FindByID(s.db(ctx), id)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, errorx.NotFoundError
	}
	v := model.NewAdminView(a)
	return &v, nil
}

// ChangePassword checks the current password and sets a new one. Every
// session of the admin ends; this one goes on with the session returned.
func (s *Service) ChangePassword(ctx context.Context, actor Actor, current, next string, meta model.ClientMeta) (*model.Session, error) {
	if err := CheckPassword(next); err != nil {
		return nil, err
	}
	ok, err := security.VerifyPassword(actor.Admin.PasswordHash, current)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apierr.InvalidPasswordError
	}
	hash, err := security.HashPassword(next)
	if err != nil {
		return nil, err
	}
	var out *model.Session
	err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
		a, err := s.admins.FindByIDForUpdate(tx, actor.Admin.ID)
		if err != nil || a == nil {
			return errors.Join(err, errorx.NotFoundError)
		}
		if err := s.admins.Update(tx, a.ID, map[string]any{"password_hash": hash}); err != nil {
			return err
		}
		tv, err := s.sessions.RevokeAll(tx, a.ID)
		if err != nil {
			return err
		}
		a.TokenVersion = tv
		if err := s.audit.Record(tx, audit.Entry{AdminID: a.ID, Action: audit.ActionPasswordChange,
			TargetType: audit.TargetAdmin, TargetID: idOf(a.ID), IP: actor.IP}); err != nil {
			return err
		}
		out, _, err = s.sessions.Issue(ctx, tx, a, meta, "") // also publishes the new version
		return err
	})
	return out, err
}

// ------------------------------------------------------------------ management

// List returns a page of admins.
func (s *Service) List(ctx context.Context, offset, limit int) ([]model.AdminView, int64, error) {
	list, total, err := s.admins.List(s.db(ctx), offset, limit)
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.AdminView, 0, len(list))
	for _, a := range list {
		out = append(out, model.NewAdminView(a))
	}
	return out, total, nil
}

// CreateInput is a new admin. The password is the initial one, which the
// super admin hands over; the admin enrolls TOTP on the first login.
type CreateInput struct {
	Email, Name, Role, Password, Reason string
}

// adminState is what the audit log keeps of an admin (never secrets).
type adminState struct {
	Email       string `json:"email,omitempty"`
	Name        string `json:"name,omitempty"`
	Role        string `json:"role,omitempty"`
	Status      string `json:"status,omitempty"`
	TotpEnabled *bool  `json:"totp_enabled,omitempty"`
	Locked      *bool  `json:"locked,omitempty"` // failed sign-ins counted or a lockout (admin CLI)
}

func (s *Service) Create(ctx context.Context, actor Actor, in CreateInput) (*model.AdminView, error) {
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return nil, err
	}
	name, err := NormalizeName(in.Name)
	if err != nil {
		return nil, err
	}
	if !rbac.ValidRole(in.Role) {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "unknown role")
	}
	if err := CheckPassword(in.Password); err != nil {
		return nil, err
	}
	hash, err := security.HashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	a := &entity.AdminUser{Email: email, PasswordHash: hash, Name: name, Role: in.Role, Status: entity.StatusActive,
		TokenVersion: 1, CreatedAt: now, UpdatedAt: now}
	err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.admins.Create(tx, a); err != nil {
			if isDuplicate(err) {
				return errorx.Errorf(errorx.ErrorCodeConflict, "email already used by another admin")
			}
			return err
		}
		return s.audit.Record(tx, audit.Entry{AdminID: actor.Admin.ID, Action: audit.ActionAdminCreate,
			TargetType: audit.TargetAdmin, TargetID: idOf(a.ID), Reason: in.Reason, IP: actor.IP,
			After: adminState{Email: email, Name: name, Role: in.Role, Status: entity.StatusActive}})
	})
	if err != nil {
		return nil, err
	}
	v := model.NewAdminView(a)
	return &v, nil
}

// UpdateInput changes an admin; nil fields stay as they are.
type UpdateInput struct {
	Name, Role, Status *string
	Reason             string
}

// Update changes another admin's name, role or status. A new role or status
// ends the admin's sessions, so it applies at once. An admin cannot change
// their own role or status, and the last active super admin cannot be
// demoted or disabled: the back office is never left without one.
func (s *Service) Update(ctx context.Context, actor Actor, id uint64, in UpdateInput) (*model.AdminView, error) {
	if in.Name != nil {
		name, err := NormalizeName(*in.Name)
		if err != nil {
			return nil, err
		}
		in.Name = &name
	}
	if in.Role != nil && !rbac.ValidRole(*in.Role) {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "unknown role")
	}
	if in.Status != nil && *in.Status != entity.StatusActive && *in.Status != entity.StatusDisabled {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "status is active or disabled")
	}
	if id == actor.Admin.ID && (in.Role != nil || in.Status != nil) {
		return nil, errorx.Errorf(errorx.ErrorCodeForbidden, "you cannot change your own role or status")
	}
	var out *entity.AdminUser
	var tv uint32
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		// the super admins first, then the admin: the same order everywhere
		supers, err := s.admins.LockActiveSuperAdmins(tx, rbac.RoleSuperAdmin)
		if err != nil {
			return err
		}
		a, err := s.admins.FindByIDForUpdate(tx, id)
		if err != nil {
			return err
		}
		if a == nil {
			return errorx.NotFoundError
		}
		wasActiveSuper := a.Role == rbac.RoleSuperAdmin && a.Status == entity.StatusActive
		before, after := adminState{}, adminState{}
		values := map[string]any{}
		if in.Name != nil && *in.Name != a.Name {
			before.Name, after.Name, values["name"] = a.Name, *in.Name, *in.Name
			a.Name = *in.Name
		}
		access := false
		if in.Role != nil && *in.Role != a.Role {
			before.Role, after.Role, values["role"] = a.Role, *in.Role, *in.Role
			a.Role, access = *in.Role, true
		}
		if in.Status != nil && *in.Status != a.Status {
			before.Status, after.Status, values["status"] = a.Status, *in.Status, *in.Status
			a.Status, access = *in.Status, true
		}
		if len(values) == 0 {
			out = a
			return nil
		}
		isActiveSuper := a.Role == rbac.RoleSuperAdmin && a.Status == entity.StatusActive
		if wasActiveSuper && !isActiveSuper && supers <= 1 {
			return errorx.Errorf(errorx.ErrorCodeConflict, "the last active super admin cannot be demoted or disabled")
		}
		if err := s.admins.Update(tx, a.ID, values); err != nil {
			return err
		}
		if access {
			if tv, err = s.sessions.RevokeAll(tx, a.ID); err != nil {
				return err
			}
		}
		out = a
		return s.audit.Record(tx, audit.Entry{AdminID: actor.Admin.ID, Action: audit.ActionAdminUpdate,
			TargetType: audit.TargetAdmin, TargetID: idOf(a.ID), Before: before, After: after, Reason: in.Reason, IP: actor.IP})
	})
	if err != nil {
		return nil, err
	}
	if tv != 0 {
		if err := s.sessions.PublishVersion(ctx, out.ID, tv); err != nil {
			return nil, err
		}
	}
	v := model.NewAdminView(out)
	return &v, nil
}

// ResetTOTP clears another admin's TOTP and ends their sessions: on their
// next login they enroll a new authenticator (a lost phone).
func (s *Service) ResetTOTP(ctx context.Context, actor Actor, id uint64, reason string) (*model.AdminView, error) {
	if id == actor.Admin.ID {
		return nil, errorx.Errorf(errorx.ErrorCodeForbidden, "you cannot reset your own TOTP")
	}
	var out *entity.AdminUser
	var tv uint32
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		a, err := s.admins.FindByIDForUpdate(tx, id)
		if err != nil {
			return err
		}
		if a == nil {
			return errorx.NotFoundError
		}
		was := a.TotpEnabled
		if err := s.admins.Update(tx, a.ID, map[string]any{"totp_secret_enc": nil, "totp_enabled": false}); err != nil {
			return err
		}
		if tv, err = s.sessions.RevokeAll(tx, a.ID); err != nil {
			return err
		}
		a.TotpEnabled, a.TotpSecretEnc, out = false, nil, a
		off := false
		return s.audit.Record(tx, audit.Entry{AdminID: actor.Admin.ID, Action: audit.ActionAdminTOTPReset,
			TargetType: audit.TargetAdmin, TargetID: idOf(a.ID), Before: adminState{TotpEnabled: &was},
			After: adminState{TotpEnabled: &off}, Reason: reason, IP: actor.IP})
	})
	if err != nil {
		return nil, err
	}
	if err := s.sessions.PublishVersion(ctx, out.ID, tv); err != nil {
		return nil, err
	}
	v := model.NewAdminView(out)
	return &v, nil
}
