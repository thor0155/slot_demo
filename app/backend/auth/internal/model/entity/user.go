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
	ID         uint64
	UserID     uint64
	FamilyID   string
	TokenHash  []byte
	ExpiresAt  time.Time
	RevokedAt  *time.Time
	ReplacedBy *uint64
	UserAgent  string
	IP         string `gorm:"column:ip"`
	CreatedAt  time.Time
}

func (*RefreshToken) TableName() string { return "refresh_tokens" }

const (
	LoginResultSuccess     = "success"
	LoginResultBadPassword = "bad_password"
	LoginResultLocked      = "locked"
	LoginResultMfaFailed   = "mfa_failed"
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
