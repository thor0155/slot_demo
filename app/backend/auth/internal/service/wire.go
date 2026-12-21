package service

import (
	"slotdemo/auth/internal/service/accounts"
	"slotdemo/auth/internal/service/codes"
	"slotdemo/auth/internal/service/infra"
	"slotdemo/auth/internal/service/mails"
	"slotdemo/auth/internal/service/members"
	"slotdemo/auth/internal/service/mfa"
	"slotdemo/auth/internal/service/recovery"
	"slotdemo/auth/internal/service/sessions"
	"slotdemo/auth/internal/service/tokens"
	"slotdemo/auth/internal/service/totpreset"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	infra.ProvideSet,
	codes.ProvideSet,
	mails.ProvideSet,
	mfa.ProvideSet,
	recovery.ProvideSet,
	tokens.ProvideSet,
	accounts.ProvideSet,
	sessions.ProvideSet,
	members.ProvideSet,
	totpreset.ProvideSet,
	// a TOTP reset clears the recovery codes
	wire.Bind(new(members.Recovery), new(*recovery.Service)),
	wire.Bind(new(totpreset.Recovery), new(*recovery.Service)),
)
