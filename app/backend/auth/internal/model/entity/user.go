// Package entity holds the GORM models of auth_db. The schema itself is owned
// by cmd/migrate; keep these in step with the latest migration.
package entity

import "time"

const (
	UserStatusPending = "pending"
	UserStatusActive  = "active"
	UserStatusBanned  = "banned"
)

type User struct {
	ID               uint64
	Email            string
	PasswordHash     string
	Nickname         string
	Lang             string // the language of the player's mails: en or zh-TW
	Status           string
	TotpSecretEnc    []byte
	TotpEnabled      bool
	TokenVersion     uint32
	FailedLoginCount uint32
	LockedUntil      *time.Time
	LastLoginAt      *time.Time
	LastLoginIP      string `gorm:"column:last_login_ip"`
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (*User) TableName() string { return "users" }

type RefreshToken struct {
	ID        uint64
	UserID    uint64
	FamilyID  string
	TokenHash []byte
	ExpiresAt time.Time
	// SessionExpiresAt is when the family's session ends, however often it
	// is rotated: ExpiresAt never passes it. Nil: no limit.
	SessionExpiresAt *time.Time
	RevokedAt        *time.Time
	ReplacedBy       *uint64
	UserAgent        string
	IP               string `gorm:"column:ip"`
	CreatedAt        time.Time
}

func (*RefreshToken) TableName() string { return "refresh_tokens" }

const (
	LoginResultSuccess     = "success"
	LoginResultBadPassword = "bad_password"
	LoginResultLocked      = "locked"
	LoginResultMfaFailed   = "mfa_failed"
	// LoginResultRecoveryCode is a login whose second step was a recovery
	// code, not a TOTP code.
	LoginResultRecoveryCode = "recovery_code"
	// LoginResultTotpReset is a login without a second step: the player's
	// own TOTP reset request came due and turned TOTP off.
	LoginResultTotpReset = "totp_reset"
)

type LoginLog struct {
	ID        uint64
	UserID    uint64
	IP        string `gorm:"column:ip"`
	UserAgent string
	Result    string
	CreatedAt time.Time
}

func (*LoginLog) TableName() string { return "login_logs" }

// TotpRecoveryCode is one single-use recovery code of a player with TOTP on;
// only its SHA-256 is kept.
type TotpRecoveryCode struct {
	ID        uint64
	UserID    uint64
	CodeHash  []byte
	UsedAt    *time.Time
	CreatedAt time.Time
}

func (*TotpRecoveryCode) TableName() string { return "totp_recovery_codes" }

// TotpReset is a support TOTP reset, by the idempotency key admin sent:
// written in the reset's transaction, so a retry finds the reset.
type TotpReset struct {
	IdempotencyKey string
	UserID         uint64
	CreatedAt      time.Time
}

func (*TotpReset) TableName() string { return "totp_resets" }

const (
	TotpResetPending   = "pending"
	TotpResetCancelled = "cancelled"
	TotpResetDone      = "done"
)

// TotpResetRequest is a player's own request to turn TOTP off, made from
// the sign-in page without an authenticator or a recovery code; it takes
// effect at the first password sign-in after DueAt, unless cancelled.
type TotpResetRequest struct {
	ID        uint64
	UserID    uint64
	Status    string
	DueAt     time.Time
	IP        string
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (*TotpResetRequest) TableName() string { return "totp_reset_requests" }
