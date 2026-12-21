// Package model holds the admin API's request metadata and response views.
package model

import (
	"strconv"
	"time"

	"slotdemo/admin/internal/model/entity"
	"slotdemo/admin/internal/service/rbac"
)

// ClientMeta is where a request came from, for refresh tokens and the audit log.
type ClientMeta struct {
	IP        string
	UserAgent string
}

// AdminView is an admin as the API shows it (ids are strings: docs/07-protocol.md).
type AdminView struct {
	ID          string            `json:"id"`
	Email       string            `json:"email"`
	Name        string            `json:"name"`
	Role        string            `json:"role"`
	Status      string            `json:"status"`
	TotpEnabled bool              `json:"totp_enabled"`
	Permissions []rbac.Permission `json:"permissions"`
	// AdjustLimit is the most credits one wallet adjustment of this admin
	// may move, for the admin web's form; null when the role has no limit
	// or may not adjust. Set only on the admin's own view (see WithLimits).
	AdjustLimit *int64 `json:"adjust_limit"`
	// ApprovalThreshold: an adjustment of more credits waits for a second
	// admin; null when the admin may not adjust or nothing waits.
	ApprovalThreshold *int64     `json:"approval_threshold"`
	LastLoginAt       *time.Time `json:"last_login_at"`
	CreatedAt         time.Time  `json:"created_at"`
}

func NewAdminView(a *entity.AdminUser) AdminView {
	perms := rbac.Permissions(a.Role)
	if perms == nil {
		perms = []rbac.Permission{}
	}
	return AdminView{ID: strconv.FormatUint(a.ID, 10), Email: a.Email, Name: a.Name, Role: a.Role, Status: a.Status,
		TotpEnabled: a.TotpEnabled, Permissions: perms, LastLoginAt: a.LastLoginAt, CreatedAt: a.CreatedAt}
}

// WithLimits adds what only the admin's own view carries: the adjust limit
// (config adjustLimit) and the approval threshold (approvalThreshold),
// which the backend enforces anyway.
func (v AdminView) WithLimits(role string, adjustLimit, approvalThreshold int64) AdminView {
	adjusts := rbac.Allowed(role, rbac.PermWalletAdjust) || rbac.Allowed(role, rbac.PermWalletBonus)
	if adjusts && !rbac.Allowed(role, rbac.PermWalletAdjustUnlimited) {
		v.AdjustLimit = &adjustLimit
	}
	if adjusts && approvalThreshold > 0 {
		v.ApprovalThreshold = &approvalThreshold
	}
	return v
}

// StepUp is a grant of the sensitive actions: the token the admin web sends
// in X-Step-Up until it ends.
type StepUp struct {
	Token string    `json:"step_up_token"`
	Until time.Time `json:"until"`
}

// Session is a completed login: the access token, and the refresh token
// that the handler sets as an HttpOnly cookie and never puts in the body.
type Session struct {
	AccessToken  string    `json:"access_token"`
	TokenType    string    `json:"token_type"`
	ExpiresIn    int64     `json:"expires_in"`
	Admin        AdminView `json:"admin"`
	RefreshToken string    `json:"-"`
}

// LoginStep is the answer to a password: the TOTP code comes next, with
// mfa_token; or, on a first login, TOTP enrollment with enroll_token and
// the new secret.
type LoginStep struct {
	MfaRequired    bool   `json:"mfa_required,omitempty"`
	MfaToken       string `json:"mfa_token,omitempty"`
	EnrollRequired bool   `json:"enroll_required,omitempty"`
	EnrollToken    string `json:"enroll_token,omitempty"`
	Secret         string `json:"secret,omitempty"`
	OtpauthURI     string `json:"otpauth_uri,omitempty"`
}

// AuditLogView is one audit entry; before and after are the stored JSON.
type AuditLogView struct {
	ID         string    `json:"id"`
	AdminID    string    `json:"admin_id"`
	AdminEmail string    `json:"admin_email"`
	Action     string    `json:"action"`
	TargetType string    `json:"target_type"`
	TargetID   string    `json:"target_id"`
	Before     *RawJSON  `json:"before"`
	After      *RawJSON  `json:"after"`
	Reason     string    `json:"reason"`
	IP         string    `json:"ip"`
	CreatedAt  time.Time `json:"created_at"`
}

// RawJSON is stored JSON written out as it is.
type RawJSON string

func (r RawJSON) MarshalJSON() ([]byte, error) { return []byte(r), nil }

// Raw returns s as RawJSON, nil for nil.
func Raw(s *string) *RawJSON {
	if s == nil {
		return nil
	}
	r := RawJSON(*s)
	return &r
}
