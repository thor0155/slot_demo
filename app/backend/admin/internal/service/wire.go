package service

import (
	"slotdemo/admin/internal/service/admins"
	"slotdemo/admin/internal/service/approvals"
	"slotdemo/admin/internal/service/audit"
	"slotdemo/admin/internal/service/catalog"
	"slotdemo/admin/internal/service/finance"
	"slotdemo/admin/internal/service/infra"
	"slotdemo/admin/internal/service/members"
	"slotdemo/admin/internal/service/mfa"
	"slotdemo/admin/internal/service/monitor"
	"slotdemo/admin/internal/service/sessions"
	"slotdemo/admin/internal/service/stepup"
	"slotdemo/admin/internal/service/upstream"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/obj"
)

var ProvideSet = wire.NewSet(
	infra.ProvideSet,
	mfa.ProvideSet,
	audit.ProvideSet,
	sessions.ProvideSet,
	stepup.ProvideSet,
	admins.ProvideSet,
	upstream.ProvideSet,
	members.ProvideSet,
	approvals.ProvideSet,
	// an approval makes the adjustment
	wire.Bind(new(approvals.Adjuster), new(*members.Service)),
	catalog.ProvideSet,
	finance.ProvideSet,
	monitor.ProvideSet,
	ProvideServiceObjects,
)

type Objects obj.Objects

// ProvideServiceObjects lists the background workers the lifecycle starts
// and stops. A worker nothing depends on is only built if it is listed here.
func ProvideServiceObjects(m monitor.Objects, u upstream.Objects) Objects {
	return append(Objects(m), u...)
}
