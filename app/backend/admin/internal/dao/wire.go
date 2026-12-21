package dao

import (
	"slotdemo/admin/internal/dao/admind"
	"slotdemo/admin/internal/dao/approvald"
	"slotdemo/admin/internal/dao/auditd"
	"slotdemo/admin/internal/dao/tokend"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	admind.ProvideSet,
	tokend.ProvideSet,
	auditd.ProvideSet,
	approvald.ProvideSet,
)
