// Package v202612080000 is the initial auth schema. Entities here are a frozen
// snapshot: never import them from application code, and never edit them after
// release; add a new migration instead.
package v202612080000

import "time"

type User struct {
	ID               uint64 `gorm:"primaryKey;autoIncrement"`
	Email            string `gorm:"size:254;not null;uniqueIndex"`
	PasswordHash     string `gorm:"size:255;not null"`
	Nickname         string `gorm:"size:32;not null"`
	Status           string `gorm:"size:16;not null;index"` // pending / active / banned
	TotpSecretEnc    []byte `gorm:"type:varbinary(255)"`
	TotpEnabled      bool   `gorm:"not null;default:false"`
	TokenVersion     uint32 `gorm:"not null;default:1"`
	FailedLoginCount uint32 `gorm:"not null;default:0"`
	LockedUntil      *time.Time
	LastLoginAt      *time.Time
	LastLoginIP      string    `gorm:"size:45"`
	CreatedAt        time.Time `gorm:"not null;index"`
	UpdatedAt        time.Time `gorm:"not null"`
}

func (*User) TableName() string { return "users" }

type RefreshToken struct {
	ID         uint64    `gorm:"primaryKey;autoIncrement"`
	UserID     uint64    `gorm:"not null;index"`
	FamilyID   string    `gorm:"size:36;not null;index"`
	TokenHash  []byte    `gorm:"type:binary(32);not null;uniqueIndex"`
	ExpiresAt  time.Time `gorm:"not null"`
	RevokedAt  *time.Time
	ReplacedBy *uint64
	UserAgent  string    `gorm:"size:255"`
	IP         string    `gorm:"size:45"`
	CreatedAt  time.Time `gorm:"not null"`
}

func (*RefreshToken) TableName() string { return "refresh_tokens" }

type LoginLog struct {
	ID        uint64    `gorm:"primaryKey;autoIncrement"`
	UserID    uint64    `gorm:"not null;index:idx_login_logs_user_created,priority:1"`
	IP        string    `gorm:"size:45"`
	UserAgent string    `gorm:"size:255"`
	Result    string    `gorm:"size:16;not null"` // success / bad_password / locked / mfa_failed
	CreatedAt time.Time `gorm:"not null;index:idx_login_logs_user_created,priority:2"`
}

func (*LoginLog) TableName() string { return "login_logs" }
