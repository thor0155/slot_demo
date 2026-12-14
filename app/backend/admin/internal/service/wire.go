package service

import (
	"slotdemo/admin/internal/service/admins"
	"slotdemo/admin/internal/service/audit"
	"slotdemo/admin/internal/service/catalog"
	"slotdemo/admin/internal/service/infra"
	"slotdemo/admin/internal/service/members"
	"slotdemo/admin/internal/service/mfa"
	"slotdemo/admin/internal/service/sessions"
	"slotdemo/admin/internal/service/upstream"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	infra.ProvideSet,
	mfa.ProvideSet,
	audit.ProvideSet,
	sessions.ProvideSet,
	admins.ProvideSet,
	upstream.ProvideSet,
	members.ProvideSet,
	catalog.ProvideSet,
)
