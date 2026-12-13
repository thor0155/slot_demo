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
	assert.Equal(t, []Permission{PermAdminsManage, PermAuditView}, Permissions(RoleSuperAdmin))
	assert.Empty(t, Permissions(RoleViewer))
}
