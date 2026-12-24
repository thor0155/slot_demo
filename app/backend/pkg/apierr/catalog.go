package apierr

//go:generate go run ./gen

import (
	"encoding/json"

	"github.com/thor0155/go-framework/errorx"
)

// Client is a front end that shows an error to a person in their language,
// by its code: it has a text of its own for every code it may be answered
// with (docs/07-protocol.md#texts-and-translations).
type Client string

const (
	PlatformWeb Client = "platform-web"
	GameClient  Client = "game-client"
	AdminWeb    Client = "admin-web"
)

var (
	everyone = []Client{PlatformWeb, GameClient, AdminWeb}
	players  = []Client{PlatformWeb, GameClient}
	admins   = []Client{AdminWeb}
)

// Catalog is every code a service answers with, errorx's generic ones
// included, and the clients that must have a text for it. go generate writes
// it to codes.json, which each client's tests read: a code added here
// without its text in a client fails that client's tests. A code no client
// shows (one only a game provider gets) has no clients.
var Catalog = map[errorx.ErrorCode][]Client{
	// errorx's generic codes.
	errorx.ErrorCodeFailure:         everyone,
	errorx.ErrorCodeInvalidRequest:  everyone,
	errorx.ErrorCodeUnauthorized:    everyone,
	errorx.ErrorCodeForbidden:       everyone,
	errorx.ErrorCodeNotFound:        everyone,
	errorx.ErrorCodeConflict:        everyone,
	errorx.ErrorCodeTokenExpired:    everyone,
	errorx.ErrorCodeInvalidToken:    everyone,
	errorx.ErrorCodeTooManyRequests: everyone,

	// Signing in, for players and admins alike.
	CodeInvalidPassword:    everyone,
	CodeInvalidCredentials: everyone,
	CodeInvalidOTP:         everyone,
	CodeMfaRequired:        everyone,
	CodeAccountLocked:      everyone,
	CodeWeakPassword:       everyone,
	CodeEmailNotVerified:   players,
	CodeAccountBanned:      players,

	// Play and top-ups; admin-web is handed some on by admin's upstream.
	CodeInsufficientBalance:   everyone,
	CodeMaintenance:           everyone,
	CodeRoundClosed:           admins,
	CodeTransactionRolledBack: admins,
	CodeWalletUnavailable:     players,
	CodeSpinCancelled:         players,
	CodeDepositLimitExceeded:  players,
	CodeProviderUnavailable:   players,

	// The back office.
	CodeStepUpRequired:      admins,
	CodeEmailTaken:          {PlatformWeb, AdminWeb}, // a player's on registering, an admin's
	CodeLastSuperAdmin:      admins,
	CodeSelfChange:          admins,
	CodeGameExists:          admins,
	CodeMemberNotVerified:   admins,
	CodeBonusOnly:           admins,
	CodeAdjustLimitExceeded: admins,
	CodeOwnRequest:          admins,
	CodeApprovalInProgress:  admins,
	CodeRequestClosed:       admins,
}

// CodesJSON is the catalog as codes.json holds it: each code, sorted, with
// its clients.
func CodesJSON() ([]byte, error) {
	b, err := json.MarshalIndent(Catalog, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
