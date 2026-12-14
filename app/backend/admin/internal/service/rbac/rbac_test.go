package rbac

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRoles(t *testing.T) {
	for _, r := range Roles {
		assert.True(t, ValidRole(r), r)
	}
	assert.False(t, ValidRole("finance"), "finance comes with the reports")
	assert.False(t, ValidRole(""))

	assert.True(t, Allowed(RoleSuperAdmin, PermAdminsManage))
	assert.True(t, Allowed(RoleSuperAdmin, PermAuditView))
	for _, r := range []string{RoleOperator, RoleViewer, "nobody"} {
		assert.False(t, Allowed(r, PermAdminsManage), r)
		assert.False(t, Allowed(r, PermAuditView), r)
	}
	assert.Equal(t, []Permission{PermMembersView}, Permissions(RoleViewer))
	assert.Equal(t, []Permission{PermCatalogManage, PermMembersKick, PermMembersStatus, PermMembersView, PermWalletAdjust},
		Permissions(RoleOperator))
	assert.False(t, Allowed(RoleViewer, PermMembersKick))
	assert.False(t, Allowed(RoleViewer, PermCatalogManage))
	assert.True(t, Allowed(RoleSuperAdmin, PermWalletAdjustUnlimited))
	assert.False(t, Allowed(RoleOperator, PermWalletAdjustUnlimited))
	assert.False(t, Allowed(RoleViewer, PermWalletAdjust))
	assert.False(t, Allowed(RoleViewer, PermMembersStatus))
	assert.False(t, Allowed("nobody", PermMembersView))
}
