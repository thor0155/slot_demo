package admins

import (
	"strconv"
	"time"

	"slotdemo/admin/internal/dao/admind"
	"slotdemo/admin/internal/dao/auditd"
	"slotdemo/admin/internal/dao/tokend"
	"slotdemo/admin/internal/model/entity"
	"slotdemo/admin/internal/service/audit"
	"slotdemo/admin/internal/service/rbac"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/security"
	"gorm.io/gorm"
)

// The admin CLI (cmd/migrate: admin create, admin reset) works on the
// database alone, for whoever can run the migrate image: a first admin
// when the bootstrap was not configured, and a way back in when no super
// admin can sign in. Its changes are audited with audit.CLIAdminID.

// CLICreateInput is a new admin from the CLI. The admin enrolls TOTP on
// the first login.
type CLICreateInput struct {
	Email, Name, Role, Password, Reason string
}

// CLICreate creates an admin, whether or not admins exist.
func CLICreate(db *gorm.DB, in CLICreateInput) (*entity.AdminUser, error) {
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return nil, err
	}
	name, err := NormalizeName(in.Name)
	if err != nil {
		return nil, err
	}
	if !rbac.ValidRole(in.Role) {
		return nil, errors.Newf("unknown role %q", in.Role)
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
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := admind.NewAdminDao().Create(tx, a); err != nil {
			if isDuplicate(err) {
				return errors.Newf("an admin with email %s already exists: use admin reset", email)
			}
			return err
		}
		return audit.Write(tx, auditd.NewAuditDao(), audit.Entry{AdminID: audit.CLIAdminID, Action: audit.ActionAdminCreate,
			TargetType: audit.TargetAdmin, TargetID: idOf(a.ID), Reason: in.Reason,
			After: adminState{Email: email, Name: name, Role: in.Role, Status: entity.StatusActive}})
	})
	if err != nil {
		return nil, err
	}
	return a, nil
}

var errNoChange = errors.New("nothing changed: the admin is already active, unlocked and in that role")

// CLIResetInput says what to reset; empty fields are left alone.
type CLIResetInput struct {
	Email    string
	Password string // a new password
	TOTP     bool   // clear TOTP: the admin enrolls again on the next login
	Activate bool   // set the status to active and clear a login lockout
	Role     string // a new role
	Reason   string
}

// CLIReset changes an admin found by email and ends their sessions: their
// refresh tokens are revoked at once and the token version goes up. Access
// tokens already issued keep working until they expire (accessTTL, 15
// minutes by default), since the CLI does not reach Redis; the dashboard,
// which checks the database's token version too, closes within 15 seconds.
func CLIReset(db *gorm.DB, in CLIResetInput) (*entity.AdminUser, error) {
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return nil, err
	}
	if in.Password == "" && !in.TOTP && !in.Activate && in.Role == "" {
		return nil, errors.New("nothing to reset: give --password-stdin, --password (ADMIN_PASSWORD), --totp, --activate or --role")
	}
	if in.Role != "" && !rbac.ValidRole(in.Role) {
		return nil, errors.Newf("unknown role %q", in.Role)
	}
	var hash string
	if in.Password != "" {
		if err := CheckPassword(in.Password); err != nil {
			return nil, err
		}
		if hash, err = security.HashPassword(in.Password); err != nil {
			return nil, err
		}
	}
	admins, logs := admind.NewAdminDao(), auditd.NewAuditDao()
	var out *entity.AdminUser
	err = db.Transaction(func(tx *gorm.DB) error {
		// the super admins first, then the admin: the same order as Update
		supers, err := admins.LockActiveSuperAdmins(tx, rbac.RoleSuperAdmin)
		if err != nil {
			return err
		}
		found, err := admins.FindByEmail(tx, email)
		if err != nil {
			return err
		}
		if found == nil {
			return errors.Newf("no admin with email %s: use admin create", email)
		}
		a, err := admins.FindByIDForUpdate(tx, found.ID)
		if err != nil {
			return err
		}
		id := idOf(a.ID)
		record := func(action string, before, after any) error {
			return audit.Write(tx, logs, audit.Entry{AdminID: audit.CLIAdminID, Action: action,
				TargetType: audit.TargetAdmin, TargetID: id, Before: before, After: after, Reason: in.Reason})
		}
		if hash != "" {
			if err := admins.Update(tx, a.ID, map[string]any{"password_hash": hash}); err != nil {
				return err
			}
			if err := record(audit.ActionAdminPassword, nil, nil); err != nil {
				return err
			}
		}
		if in.TOTP {
			was, off := a.TotpEnabled, false
			if err := admins.Update(tx, a.ID, map[string]any{"totp_secret_enc": nil, "totp_enabled": false}); err != nil {
				return err
			}
			if err := record(audit.ActionAdminTOTPReset, adminState{TotpEnabled: &was}, adminState{TotpEnabled: &off}); err != nil {
				return err
			}
			a.TotpEnabled, a.TotpSecretEnc = false, nil
		}
		// supers counts the active super admins before this reset: whether
		// this one is among them is its status before --activate
		wasActiveSuper := a.Role == rbac.RoleSuperAdmin && a.Status == entity.StatusActive
		before, after, values := adminState{}, adminState{}, map[string]any{}
		if in.Activate {
			if a.FailedLoginCount > 0 || a.LockedUntil != nil {
				on, off := true, false
				before.Locked, after.Locked = &on, &off
				values["failed_login_count"], values["locked_until"] = 0, nil
			}
			if a.Status != entity.StatusActive {
				before.Status, after.Status, values["status"] = a.Status, entity.StatusActive, entity.StatusActive
				a.Status = entity.StatusActive
			}
		}
		if in.Role != "" && in.Role != a.Role {
			if wasActiveSuper && supers <= 1 {
				return errors.New("the last active super admin cannot be demoted")
			}
			before.Role, after.Role, values["role"] = a.Role, in.Role, in.Role
			a.Role = in.Role
		}
		if len(values) > 0 {
			if err := admins.Update(tx, a.ID, values); err != nil {
				return err
			}
			if err := record(audit.ActionAdminUpdate, before, after); err != nil {
				return err
			}
		}
		if hash == "" && !in.TOTP && len(values) == 0 {
			// already active, unlocked and in that role: no change, so the
			// admin's sessions stay
			return errNoChange
		}
		if _, err := admins.IncrementTokenVersion(tx, a.ID); err != nil {
			return err
		}
		if err := tokend.NewRefreshTokenDao().RevokeAllForAdmin(tx, a.ID, time.Now()); err != nil {
			return err
		}
		out = a
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// AdminLabel names an admin in the CLI's output.
func AdminLabel(a *entity.AdminUser) string {
	return a.Email + " (id " + strconv.FormatUint(a.ID, 10) + ", " + a.Role + ", " + a.Status + ")"
}
