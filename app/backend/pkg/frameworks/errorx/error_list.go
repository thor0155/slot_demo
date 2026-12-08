package errorx

var (
	FailureError             = NewCodeError(ErrorCodeFailure, "failure")
	InvalidRequestError      = NewCodeError(ErrorCodeInvalidRequest, "invalid request")
	UnauthorizedError        = NewCodeError(ErrorCodeUnauthorized, "unauthorized")
	ForbiddenError           = NewCodeError(ErrorCodeForbidden, "forbidden")
	NotFoundError            = NewCodeError(ErrorCodeNotFound, "not found")
	ConflictError            = NewCodeError(ErrorCodeConflict, "conflict")
	TokenExpiredError        = NewCodeError(ErrorCodeTokenExpired, "token expired")
	InvalidTokenError        = NewCodeError(ErrorCodeInvalidToken, "invalid token")
	InvalidPasswordError     = NewCodeError(ErrorCodeInvalidPassword, "invalid password")
	InvalidCredentialsError  = NewCodeError(ErrorCodeInvalidCredentials, "invalid email or password")
	InvalidOTPError          = NewCodeError(ErrorCodeInvalidOTP, "invalid otp")
	MfaRequiredError         = NewCodeError(ErrorCodeMfaRequired, "mfa required")
	EmailNotVerifiedError    = NewCodeError(ErrorCodeEmailNotVerified, "email not verified")
	AccountLockedError       = NewCodeError(ErrorCodeAccountLocked, "account temporarily locked")
	AccountBannedError       = NewCodeError(ErrorCodeAccountBanned, "account banned")
	InsufficientBalanceError = NewCodeError(ErrorCodeInsufficientBalance, "insufficient balance")
	TooManyRequestsError     = NewCodeError(ErrorCodeTooManyRequests, "too many requests")
	MaintenanceError         = NewCodeError(ErrorCodeMaintenance, "under maintenance")
)

// Errorf creates a code error with a custom, client-safe message.
func Errorf(code ErrorCode, msg string) error {
	return NewCodeError(code, msg)
}
