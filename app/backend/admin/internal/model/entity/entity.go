// Package entity maps the admin_db tables (migration v202612080000).
package entity

import "time"

// Admin statuses.
const (
	StatusActive   = "active"
	StatusDisabled = "disabled"
)

type AdminUser struct {
	ID               uint64 `gorm:"primaryKey"`
	Email            string
	PasswordHash     string
	Name             string
	Role             string // see rbac
	TotpSecretEnc    []byte
	TotpEnabled      bool
	Status           string
	TokenVersion     uint32
	FailedLoginCount uint32
	LockedUntil      *time.Time
	LastLoginAt      *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (*AdminUser) TableName() string { return "admin_users" }

type AdminRefreshToken struct {
	ID         uint64 `gorm:"primaryKey"`
	AdminID    uint64
	FamilyID   string
	TokenHash  []byte
	ExpiresAt  time.Time
	RevokedAt  *time.Time
	ReplacedBy *uint64
	UserAgent  string
	IP         string
	CreatedAt  time.Time
}

func (*AdminRefreshToken) TableName() string { return "admin_refresh_tokens" }

// AuditLog is one write made by an admin: who, what, on which target,
// the values before and after (JSON), the reason given, and from where.
type AuditLog struct {
	ID         uint64 `gorm:"primaryKey"`
	AdminID    uint64
	Action     string
	TargetType string
	TargetID   string
	Before     *string
	After      *string
	Reason     string
	IP         string
	CreatedAt  time.Time
}

func (*AuditLog) TableName() string { return "audit_logs" }
