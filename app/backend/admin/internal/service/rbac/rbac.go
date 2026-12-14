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

// Roles. finance comes with the reports (phase 5.5).
const (
	RoleSuperAdmin = "super_admin"
	RoleOperator   = "operator"
	RoleViewer     = "viewer"
)

// Roles lists every role, the strongest first.
var Roles = []string{RoleSuperAdmin, RoleOperator, RoleViewer}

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
	// PermWalletAdjustUnlimited: the same with no limit.
	PermWalletAdjustUnlimited Permission = "wallet.adjust.unlimited"
	// PermMembersKick: disconnect a member's game sessions.
	PermMembersKick Permission = "members.kick"
	// PermCatalogManage: see and change the game catalog and the
	// announcements.
	PermCatalogManage Permission = "catalog.manage"
)

var grants = map[string][]Permission{
	RoleSuperAdmin: {PermAdminsManage, PermAuditView, PermMembersView, PermMembersStatus, PermWalletAdjust,
		PermWalletAdjustUnlimited, PermMembersKick, PermCatalogManage},
	RoleOperator: {PermMembersView, PermMembersStatus, PermWalletAdjust, PermMembersKick, PermCatalogManage},
	RoleViewer:   {PermMembersView},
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
func Require(p Permission) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a := Admin(c); a == nil || !Allowed(a.Role, p) {
			httpx.Error(c, errorx.ForbiddenError)
			return
		}
		c.Next()
	}
}
