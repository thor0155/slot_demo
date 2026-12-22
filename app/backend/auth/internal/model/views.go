// Package model holds request metadata and the JSON views returned by the API.
package model

import (
	"time"

	"slotdemo/auth/internal/model/entity"
)

// ClientMeta describes the caller of a request, for login logs and tokens.
type ClientMeta struct {
	IP        string
	UserAgent string
}

type UserView struct {
	ID          uint64 `json:"id,string"`
	Email       string `json:"email"`
	Nickname    string `json:"nickname"`
	Lang        string `json:"lang"` // the language of the player's mails
	Status      string `json:"status"`
	TotpEnabled bool   `json:"totp_enabled"`
	// RecoveryCodesLeft is the number of unused recovery codes, in the
	// player's own views (/me and the TOTP changes) while TOTP is on.
	RecoveryCodesLeft *int `json:"recovery_codes_left,omitempty"`
	// TotpResetDueAt is when the player's own pending TOTP reset takes
	// effect, in the player's own view (/me).
	TotpResetDueAt *time.Time `json:"totp_reset_due_at,omitempty"`
	LastLoginAt    *time.Time `json:"last_login_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

func NewUserView(u *entity.User) *UserView {
	return &UserView{
		ID:          u.ID,
		Email:       u.Email,
		Nickname:    u.Nickname,
		Lang:        u.Lang,
		Status:      u.Status,
		TotpEnabled: u.TotpEnabled,
		LastLoginAt: u.LastLoginAt,
		CreatedAt:   u.CreatedAt,
	}
}

type TokenPair struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	TokenType    string    `json:"token_type"`
	ExpiresIn    int64     `json:"expires_in"` // seconds
	User         *UserView `json:"user"`
	// Reenroll comes with a sign-in by recovery code: it lets this client,
	// and no other session, replace the lost authenticator for a while.
	Reenroll *Reenroll `json:"reenroll,omitempty"`
}

// Reenroll is the re-enroll window of a recovery-code sign-in: the token to
// send with /me/totp/setup and /me/totp/enable, and when it stops working.
type Reenroll struct {
	Token string    `json:"token"`
	Until time.Time `json:"until"`
}

// LoginResult is either a token pair or a pending second factor.
type LoginResult struct {
	MfaRequired bool       `json:"mfa_required"`
	MfaToken    string     `json:"mfa_token,omitempty"`
	Tokens      *TokenPair `json:"tokens,omitempty"`
	// TotpResetDueAt comes with mfa_required while the player's own TOTP
	// reset is pending: when it takes effect.
	TotpResetDueAt *time.Time `json:"totp_reset_due_at,omitempty"`
	// TotpReset: the player's own TOTP reset came due and turned TOTP off at
	// this sign-in, so there was no second step.
	TotpReset bool `json:"totp_reset,omitempty"`
}

// TotpResetPending is a player's own pending TOTP reset.
type TotpResetPending struct {
	DueAt time.Time `json:"due_at"`
}

type LoginLogView struct {
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent"`
	Result    string    `json:"result"`
	CreatedAt time.Time `json:"created_at"`
}

type MemberDetail struct {
	*UserView
	LastLoginIP      string          `json:"last_login_ip"`
	FailedLoginCount uint32          `json:"failed_login_count"`
	LockedUntil      *time.Time      `json:"locked_until,omitempty"`
	RecentLogins     []*LoginLogView `json:"recent_logins"`
}

// TOTPRecovery is the player's view with a new set of recovery codes, shown
// once: after turning TOTP on and after issuing a new set.
type TOTPRecovery struct {
	*UserView
	RecoveryCodes []string `json:"recovery_codes"`
}

type TOTPSetup struct {
	Secret     string `json:"secret"`
	OtpauthURI string `json:"otpauth_uri"`
}
