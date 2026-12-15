package admins

import (
	"time"

	"slotdemo/admin/internal/model/entity"
	"slotdemo/admin/internal/service/rbac"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/security"
	"gorm.io/gorm"
)

// BootstrapInput is the first super admin (ADMIN_BOOTSTRAP_*). TOTPSecret
// is for development stacks only: the admin starts enrolled with it, so
// tests can sign in. Without it the admin enrolls on the first login.
type BootstrapInput struct {
	Email, Password, TOTPSecret string
	Box                         *security.SecretBox
}

// Bootstrap creates the first super admin when there is no admin at all, so
// a new back office can be signed into. It reports whether it created one;
// with admins already there it does nothing, every time it runs.
func Bootstrap(db *gorm.DB, in BootstrapInput) (bool, error) {
	// with admins there, in is not looked at: stale settings never fail
	var n int64
	if err := db.Model(&entity.AdminUser{}).Count(&n).Error; err != nil {
		return false, errors.WithStack(err)
	}
	if n > 0 {
		return false, nil
	}
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return false, err
	}
	if err := CheckPassword(in.Password); err != nil {
		return false, err
	}
	created := false
	err = db.Transaction(func(tx *gorm.DB) error {
		// migrate runs as one job; two at once would at worst both try, and
		// the unique email lets only one of them create the admin
		var n int64
		if err := tx.Model(&entity.AdminUser{}).Count(&n).Error; err != nil {
			return errors.WithStack(err)
		}
		if n > 0 {
			return nil
		}
		hash, err := security.HashPassword(in.Password)
		if err != nil {
			return err
		}
		now := time.Now()
		a := &entity.AdminUser{Email: email, PasswordHash: hash, Name: "Super Admin", Role: rbac.RoleSuperAdmin,
			Status: entity.StatusActive, TokenVersion: 1, CreatedAt: now, UpdatedAt: now}
		if in.TOTPSecret != "" {
			if a.TotpSecretEnc, err = in.Box.Seal([]byte(in.TOTPSecret)); err != nil {
				return err
			}
			a.TotpEnabled = true
		}
		if err := tx.Create(a).Error; err != nil {
			return errors.WithStack(err)
		}
		created = true
		return nil
	})
	return created, err
}
