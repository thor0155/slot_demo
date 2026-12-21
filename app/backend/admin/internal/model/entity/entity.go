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

// Adjust request statuses (migration v202612210000). Expired is not stored:
// a pending request past ExpiresAt is expired.
const (
	RequestPending   = "pending"
	RequestApproving = "approving" // an approver is moving the money
	RequestApproved  = "approved"
	RequestRejected  = "rejected"
	RequestExpired   = "expired"
)

// AdjustRequest is a wallet adjustment over the approval threshold, waiting
// for a second admin. Only its approval moves money, with its key.
type AdjustRequest struct {
	ID               uint64
	MemberID         uint64
	MemberEmail      string
	Kind             string
	Amount           int64
	Reason           string
	IdempotencyKey   string
	Status           string
	RequestedBy      uint64
	RequestedByEmail string
	ExpiresAt        time.Time
	DecidedBy        *uint64
	DecidedByEmail   string
	DecidedAt        *time.Time
	DecisionReason   string
	LedgerID         string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (*AdjustRequest) TableName() string { return "adjust_requests" }
