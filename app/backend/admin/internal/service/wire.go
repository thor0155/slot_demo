package service

import (
	"slotdemo/admin/internal/service/admins"
	"slotdemo/admin/internal/service/audit"
	"slotdemo/admin/internal/service/infra"
	"slotdemo/admin/internal/service/mfa"
	"slotdemo/admin/internal/service/sessions"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	infra.ProvideSet,
	mfa.ProvideSet,
	audit.ProvideSet,
	sessions.ProvideSet,
	admins.ProvideSet,
)
