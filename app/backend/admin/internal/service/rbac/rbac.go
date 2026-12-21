// Package rbac holds the admin roles and what each may do
// (docs/04-admin-service.md#roles-rbac). The backend always checks the
// permission of a request; the admin web only hides what a role lacks.
package rbac

import (
	"slices"

	"slotdemo/admin/internal/model/entity"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// Roles. finance keeps the books (docs/12-accounting.md#roles): the
// reports, reconciliation and bonuses, and views the members.
const (
	RoleSuperAdmin = "super_admin"
	RoleFinance    = "finance"
	RoleOperator   = "operator"
	RoleViewer     = "viewer"
)

// Roles lists every role, the strongest first.
var Roles = []string{RoleSuperAdmin, RoleFinance, RoleOperator, RoleViewer}

// Permission is one thing an admin may do. Later phases add theirs here.
type Permission string

const (
	// PermAdminsManage: list, create and change admins, reset their TOTP.
	PermAdminsManage Permission = "admins.manage"
	// PermAuditView: read the audit log.
	PermAuditView Permission = "audit.view"
	// PermMembersView: read members, their wallets and logins, and the
	// records: ledger, rounds and top-up orders.
	PermMembersView Permission = "members.view"
	// PermMembersStatus: ban and unban members.
	PermMembersStatus Permission = "members.status"
	// PermWalletAdjust: credit or debit a wallet, up to the adjust limit
	// (config adjustLimit) per entry.
	PermWalletAdjust Permission = "wallet.adjust"
	// PermWalletBonus: give a bonus (a credit counted against NGR), up to
	// the adjust limit per entry; not a correction.
	PermWalletBonus Permission = "wallet.bonus"
	// PermWalletAdjustUnlimited: a bonus or correction with no limit.
	PermWalletAdjustUnlimited Permission = "wallet.adjust.unlimited"
	// PermMembersKick: disconnect a member's game sessions.
	PermMembersKick Permission = "members.kick"
	// PermMembersTOTPReset: turn a member's two-step verification off, for
	// a member who lost the authenticator and every recovery code (after
	// checking who they are).
	PermMembersTOTPReset Permission = "members.totp_reset"
	// PermCatalogManage: see and change the game catalog and the
	// announcements.
	PermCatalogManage Permission = "catalog.manage"
	// PermReportsView: the revenue, top player and payment reports, and
	// their CSV export.
	PermReportsView Permission = "reports.view"
	// PermReconManage: see reconciliation runs and issues, start a run and
	// resolve an issue.
	PermReconManage Permission = "recon.manage"
)

var grants = map[string][]Permission{
	RoleSuperAdmin: {PermAdminsManage, PermAuditView, PermMembersView, PermMembersStatus, PermWalletAdjust,
		PermWalletBonus, PermWalletAdjustUnlimited, PermMembersKick, PermMembersTOTPReset, PermCatalogManage,
		PermReportsView, PermReconManage},
	RoleFinance: {PermMembersView, PermWalletBonus, PermReportsView, PermReconManage},
	RoleOperator: {PermMembersView, PermMembersStatus, PermWalletAdjust, PermMembersKick, PermMembersTOTPReset,
		PermCatalogManage},
	RoleViewer: {PermMembersView},
}

// ValidRole reports whether role exists.
func ValidRole(role string) bool {
	_, ok := grants[role]
	return ok
}

// Permissions returns what role may do, sorted.
func Permissions(role string) []Permission {
	out := slices.Clone(grants[role])
	slices.Sort(out)
	return out
}

// Allowed reports whether role has p.
func Allowed(role string, p Permission) bool {
	return slices.Contains(grants[role], p)
}

const adminKey = "rbac.admin"

// SetAdmin keeps the admin making the request (see the handler's
// middleware, which loads it after the token is verified).
func SetAdmin(c *gin.Context, a *entity.AdminUser) { c.Set(adminKey, a) }

// Admin returns the admin making the request.
func Admin(c *gin.Context) *entity.AdminUser {
	if v, ok := c.Get(adminKey); ok {
		return v.(*entity.AdminUser)
	}
	return nil
}

// Require refuses (403) a request whose admin lacks p.
func Require(p Permission) gin.HandlerFunc { return RequireAny(p) }

// RequireAny refuses (403) a request whose admin has none of ps.
func RequireAny(ps ...Permission) gin.HandlerFunc {
	return func(c *gin.Context) {
		a := Admin(c)
		if a == nil || !slices.ContainsFunc(ps, func(p Permission) bool { return Allowed(a.Role, p) }) {
			httpx.Error(c, errorx.ForbiddenError)
			return
		}
		c.Next()
	}
}
