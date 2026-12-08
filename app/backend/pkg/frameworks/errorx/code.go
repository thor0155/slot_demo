package errorx

type ErrorCode = string

// Stable error codes shared by every service and client (see docs/07-protocol.md).
// Clients branch on the code, never on the message.
const (
	ErrorCodeFailure             ErrorCode = "Failure"
	ErrorCodeInvalidRequest      ErrorCode = "InvalidRequest"
	ErrorCodeUnauthorized        ErrorCode = "Unauthorized"
	ErrorCodeForbidden           ErrorCode = "Forbidden"
	ErrorCodeNotFound            ErrorCode = "NotFound"
	ErrorCodeConflict            ErrorCode = "Conflict"
	ErrorCodeTokenExpired        ErrorCode = "TokenExpired"
	ErrorCodeInvalidToken        ErrorCode = "InvalidToken"
	ErrorCodeInvalidPassword     ErrorCode = "InvalidPassword"
	ErrorCodeInvalidCredentials  ErrorCode = "InvalidCredentials"
	ErrorCodeInvalidOTP          ErrorCode = "InvalidOTP"
	ErrorCodeMfaRequired         ErrorCode = "MfaRequired"
	ErrorCodeEmailNotVerified    ErrorCode = "EmailNotVerified"
	ErrorCodeAccountLocked       ErrorCode = "AccountLocked"
	ErrorCodeAccountBanned       ErrorCode = "AccountBanned"
	ErrorCodeWeakPassword        ErrorCode = "WeakPassword"
	ErrorCodeInsufficientBalance ErrorCode = "InsufficientBalance"
	ErrorCodeTooManyRequests     ErrorCode = "TooManyRequests"
	ErrorCodeMaintenance         ErrorCode = "Maintenance"
)
