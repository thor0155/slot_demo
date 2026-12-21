package rbac

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRoles(t *testing.T) {
	for _, r := range Roles {
		assert.True(t, ValidRole(r), r)
	}
	assert.True(t, ValidRole(RoleFinance))
	assert.False(t, ValidRole(""))

	assert.True(t, Allowed(RoleSuperAdmin, PermAdminsManage))
	assert.True(t, Allowed(RoleSuperAdmin, PermAuditView))
	for _, r := range []string{RoleOperator, RoleViewer, "nobody"} {
		assert.False(t, Allowed(r, PermAdminsManage), r)
		assert.False(t, Allowed(r, PermAuditView), r)
	}
	assert.Equal(t, []Permission{PermMembersView}, Permissions(RoleViewer))
	assert.Equal(t, []Permission{PermCatalogManage, PermMembersKick, PermMembersStatus, PermMembersTOTPReset,
		PermMembersView, PermWalletAdjust}, Permissions(RoleOperator))
	assert.True(t, Allowed(RoleSuperAdmin, PermMembersTOTPReset))
	assert.False(t, Allowed(RoleViewer, PermMembersTOTPReset))
	assert.False(t, Allowed(RoleFinance, PermMembersTOTPReset))
	assert.False(t, Allowed(RoleViewer, PermMembersKick))
	assert.False(t, Allowed(RoleViewer, PermCatalogManage))
	assert.True(t, Allowed(RoleSuperAdmin, PermWalletAdjustUnlimited))
	assert.False(t, Allowed(RoleOperator, PermWalletAdjustUnlimited))
	assert.False(t, Allowed(RoleViewer, PermWalletAdjust))
	assert.False(t, Allowed(RoleViewer, PermMembersStatus))
	assert.False(t, Allowed("nobody", PermMembersView))

	assert.Equal(t, []Permission{PermMembersView, PermReconManage, PermReportsView, PermWalletBonus},
		Permissions(RoleFinance))
	for _, r := range []string{RoleOperator, RoleViewer} {
		assert.False(t, Allowed(r, PermReportsView), r)
		assert.False(t, Allowed(r, PermReconManage), r)
		assert.False(t, Allowed(r, PermWalletBonus), r)
	}
	assert.True(t, Allowed(RoleSuperAdmin, PermReportsView))
	assert.True(t, Allowed(RoleSuperAdmin, PermReconManage))
	assert.False(t, Allowed(RoleFinance, PermWalletAdjust))
	assert.False(t, Allowed(RoleFinance, PermWalletAdjustUnlimited))
}
