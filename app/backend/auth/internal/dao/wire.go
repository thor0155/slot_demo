package dao

import (
	"slotdemo/auth/internal/dao/loginlogd"
	"slotdemo/auth/internal/dao/recoveryd"
	"slotdemo/auth/internal/dao/resetd"
	"slotdemo/auth/internal/dao/tokend"
	"slotdemo/auth/internal/dao/userd"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	userd.ProvideSet,
	tokend.ProvideSet,
	loginlogd.ProvideSet,
	recoveryd.ProvideSet,
	resetd.ProvideSet,
)
