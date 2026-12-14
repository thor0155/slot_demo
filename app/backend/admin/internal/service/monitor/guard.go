package monitor

import (
	"context"
	"strconv"

	"slotdemo/admin/internal/dao/admind"
	"slotdemo/admin/internal/model/entity"
	"slotdemo/admin/internal/service/rbac"

	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
)

// Guard admits an admin to the dashboard, and says later whether the admin
// still may watch it: a WebSocket outlives the access token it opened with.
type Guard struct {
	verifier *authx.Verifier
	versions authx.TokenVersionStore
	admins   admind.AdminDao
	mysql    db.MysqlDB
}

func NewGuard(v *authx.Verifier, versions authx.TokenVersionStore, a admind.AdminDao, mysql db.MysqlDB) *Guard {
	return &Guard{verifier: v, versions: versions, admins: a, mysql: mysql}
}

// Viewer is an admin watching the dashboard, with the token version the
// session opened with.
type Viewer struct {
	AdminID      uint64
	TokenVersion uint32
}

// Admit checks an access token as the HTTP API does, and that its admin
// may view the dashboard.
func (g *Guard) Admit(ctx context.Context, token string) (*Viewer, error) {
	claims, err := g.verifier.Verify(ctx, token)
	if err != nil {
		return nil, err
	}
	id, err := claims.SubjectID()
	if err != nil {
		return nil, errorx.InvalidTokenError
	}
	v := &Viewer{AdminID: id, TokenVersion: claims.TokenVersion}
	if err := g.Check(ctx, v); err != nil {
		return nil, err
	}
	return v, nil
}

// Check says whether v may still watch: no session ended since (a password
// change, a role change, a disabled admin), the admin active, and its role
// one that views the dashboard.
func (g *Guard) Check(ctx context.Context, v *Viewer) error {
	current, found, err := g.versions.GetVersion(ctx, strconv.FormatUint(v.AdminID, 10))
	if err != nil {
		return err
	}
	if !found || current != v.TokenVersion {
		return errorx.InvalidTokenError
	}
	a, err := g.admins.FindByID(g.mysql.Session().WithContext(ctx), v.AdminID)
	if err != nil {
		return err
	}
	// the database's version too: the admin CLI ends sessions there alone,
	// without Redis (docs/04-admin-service.md)
	if a == nil || a.Status != entity.StatusActive || a.TokenVersion != v.TokenVersion {
		return errorx.InvalidTokenError
	}
	if !rbac.Allowed(a.Role, rbac.PermMembersView) {
		return errorx.ForbiddenError
	}
	return nil
}
