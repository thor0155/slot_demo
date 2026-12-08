// Package v202612080000 is the initial admin schema (frozen snapshot).
package v202612080000

import "time"

type AdminUser struct {
	ID               uint64 `gorm:"primaryKey;autoIncrement"`
	Email            string `gorm:"size:254;not null;uniqueIndex"`
	PasswordHash     string `gorm:"size:255;not null"`
	Name             string `gorm:"size:32;not null"`
	Role             string `gorm:"size:16;not null"` // super_admin / operator / viewer
	TotpSecretEnc    []byte `gorm:"type:varbinary(255)"`
	TotpEnabled      bool   `gorm:"not null;default:false"`
	Status           string `gorm:"size:16;not null"` // active / disabled
	TokenVersion     uint32 `gorm:"not null;default:1"`
	FailedLoginCount uint32 `gorm:"not null;default:0"`
	LockedUntil      *time.Time
	LastLoginAt      *time.Time
	CreatedAt        time.Time `gorm:"not null"`
	UpdatedAt        time.Time `gorm:"not null"`
}

func (*AdminUser) TableName() string { return "admin_users" }

type AdminRefreshToken struct {
	ID         uint64    `gorm:"primaryKey;autoIncrement"`
	AdminID    uint64    `gorm:"not null;index"`
	FamilyID   string    `gorm:"size:36;not null;index"`
	TokenHash  []byte    `gorm:"type:binary(32);not null;uniqueIndex"`
	ExpiresAt  time.Time `gorm:"not null"`
	RevokedAt  *time.Time
	ReplacedBy *uint64
	UserAgent  string    `gorm:"size:255"`
	IP         string    `gorm:"size:45"`
	CreatedAt  time.Time `gorm:"not null"`
}

func (*AdminRefreshToken) TableName() string { return "admin_refresh_tokens" }

type AuditLog struct {
	ID         uint64    `gorm:"primaryKey;autoIncrement"`
	AdminID    uint64    `gorm:"not null;index"`
	Action     string    `gorm:"size:64;not null;index"`
	TargetType string    `gorm:"size:32;not null"`
	TargetID   string    `gorm:"size:64;not null;index"`
	Before     *string   `gorm:"type:json"`
	After      *string   `gorm:"type:json"`
	Reason     string    `gorm:"size:255"`
	IP         string    `gorm:"size:45"`
	CreatedAt  time.Time `gorm:"not null;index"`
}

func (*AuditLog) TableName() string { return "audit_logs" }
