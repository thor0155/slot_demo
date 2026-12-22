// Package apierr holds the error codes of the slot platform on top of the
// generic ones in go-framework's errorx, and maps each to its HTTP status (and
// those an internal gRPC API answers with to a gRPC code). Clients branch on
// the code, never on the message (see docs/07-protocol.md).
package apierr

import (
	"net/http"

	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/grpcx"
	"github.com/thor0155/go-framework/httpx"
	"google.golang.org/grpc/codes"
)

const (
	CodeInvalidPassword     errorx.ErrorCode = "InvalidPassword"
	CodeInvalidCredentials  errorx.ErrorCode = "InvalidCredentials"
	CodeInvalidOTP          errorx.ErrorCode = "InvalidOTP"
	CodeMfaRequired         errorx.ErrorCode = "MfaRequired"
	CodeEmailNotVerified    errorx.ErrorCode = "EmailNotVerified"
	CodeAccountLocked       errorx.ErrorCode = "AccountLocked"
	CodeAccountBanned       errorx.ErrorCode = "AccountBanned"
	CodeWeakPassword        errorx.ErrorCode = "WeakPassword"
	CodeInsufficientBalance errorx.ErrorCode = "InsufficientBalance"
	CodeMaintenance         errorx.ErrorCode = "Maintenance"
	// Wallet calls of a game round (platform, docs/10-platform.md).
	CodeRoundClosed           errorx.ErrorCode = "RoundClosed"
	CodeTransactionRolledBack errorx.ErrorCode = "TransactionRolledBack"
	// Spins (game).
	CodeWalletUnavailable errorx.ErrorCode = "WalletUnavailable"
	CodeSpinCancelled     errorx.ErrorCode = "SpinCancelled"
	// Top-ups (payment, docs/03-payment.md).
	CodeDepositLimitExceeded errorx.ErrorCode = "DepositLimitExceeded"
	CodeProviderUnavailable  errorx.ErrorCode = "ProviderUnavailable"
	// A sensitive admin action without a fresh TOTP code (docs/04-admin-service.md#step-up).
	CodeStepUpRequired errorx.ErrorCode = "StepUpRequired"
	// Admin actions refused for a reason the admin can act on: each has its
	// own code, so admin-web shows the reason in the admin's language rather
	// than one text for every Conflict (docs/07-protocol.md#admin-refusals).
	CodeEmailTaken          errorx.ErrorCode = "EmailTaken"
	CodeLastSuperAdmin      errorx.ErrorCode = "LastSuperAdmin"
	CodeSelfChange          errorx.ErrorCode = "SelfChange"
	CodeGameExists          errorx.ErrorCode = "GameExists"
	CodeMemberNotVerified   errorx.ErrorCode = "MemberNotVerified"
	CodeBonusOnly           errorx.ErrorCode = "BonusOnly"
	CodeAdjustLimitExceeded errorx.ErrorCode = "AdjustLimitExceeded"
	CodeOwnRequest          errorx.ErrorCode = "OwnRequest"
	CodeApprovalInProgress  errorx.ErrorCode = "ApprovalInProgress"
	CodeRequestClosed       errorx.ErrorCode = "RequestClosed"
)

var (
	InvalidPasswordError       = errorx.NewCodeError(CodeInvalidPassword, "invalid password")
	InvalidCredentialsError    = errorx.NewCodeError(CodeInvalidCredentials, "invalid email or password")
	InvalidOTPError            = errorx.NewCodeError(CodeInvalidOTP, "invalid otp")
	MfaRequiredError           = errorx.NewCodeError(CodeMfaRequired, "mfa required")
	StepUpRequiredError        = errorx.NewCodeError(CodeStepUpRequired, "a fresh totp code is required")
	EmailNotVerifiedError      = errorx.NewCodeError(CodeEmailNotVerified, "email not verified")
	AccountLockedError         = errorx.NewCodeError(CodeAccountLocked, "account temporarily locked")
	AccountBannedError         = errorx.NewCodeError(CodeAccountBanned, "account banned")
	InsufficientBalanceError   = errorx.NewCodeError(CodeInsufficientBalance, "insufficient balance")
	MaintenanceError           = errorx.NewCodeError(CodeMaintenance, "under maintenance")
	RoundClosedError           = errorx.NewCodeError(CodeRoundClosed, "round already closed")
	TransactionRolledBackError = errorx.NewCodeError(CodeTransactionRolledBack, "transaction already rolled back")
	WalletUnavailableError     = errorx.NewCodeError(CodeWalletUnavailable, "wallet unavailable, try again")
	SpinCancelledError         = errorx.NewCodeError(CodeSpinCancelled, "spin cancelled and its bet refunded")
	ProviderUnavailableError   = errorx.NewCodeError(CodeProviderUnavailable, "payment provider unavailable, try again")
)

func init() {
	for code, status := range map[errorx.ErrorCode]int{
		CodeInvalidPassword:       http.StatusBadRequest,
		CodeInvalidOTP:            http.StatusBadRequest,
		CodeWeakPassword:          http.StatusBadRequest,
		CodeInvalidCredentials:    http.StatusUnauthorized,
		CodeMfaRequired:           http.StatusUnauthorized,
		CodeStepUpRequired:        http.StatusForbidden,
		CodeEmailNotVerified:      http.StatusForbidden,
		CodeAccountBanned:         http.StatusForbidden,
		CodeInsufficientBalance:   http.StatusConflict,
		CodeRoundClosed:           http.StatusConflict,
		CodeTransactionRolledBack: http.StatusConflict,
		CodeSpinCancelled:         http.StatusConflict,
		CodeWalletUnavailable:     http.StatusServiceUnavailable,
		CodeAccountLocked:         http.StatusLocked,
		CodeMaintenance:           http.StatusServiceUnavailable,
		CodeDepositLimitExceeded:  http.StatusConflict,
		CodeProviderUnavailable:   http.StatusServiceUnavailable,
		CodeEmailTaken:            http.StatusConflict,
		CodeLastSuperAdmin:        http.StatusConflict,
		CodeSelfChange:            http.StatusForbidden,
		CodeGameExists:            http.StatusConflict,
		CodeMemberNotVerified:     http.StatusConflict,
		CodeBonusOnly:             http.StatusForbidden,
		CodeAdjustLimitExceeded:   http.StatusForbidden,
		CodeOwnRequest:            http.StatusForbidden,
		CodeApprovalInProgress:    http.StatusConflict,
		CodeRequestClosed:         http.StatusConflict,
	} {
		httpx.RegisterStatus(code, status)
	}
	// The codes an internal gRPC API answers with (docs/07-protocol.md#internal-grpc-apis):
	// a wallet change refused for the balance or the round, and a test
	// launch refused while the game's provider is suspended. Each is a
	// refusal (FailedPrecondition), so the caller gets the code; Unavailable
	// would leave the outcome unknown and lose it.
	for _, code := range []errorx.ErrorCode{CodeInsufficientBalance, CodeRoundClosed, CodeTransactionRolledBack, CodeMaintenance} {
		grpcx.RegisterCode(code, codes.FailedPrecondition)
	}
}
