package accounts

import (
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"

	"slotdemo/pkg/apierr"

	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/security"
)

// NormalizeEmail lowercases and validates a bare address (no display name).
func NormalizeEmail(s string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(s))
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || len(email) > 254 {
		return "", errorx.Errorf(errorx.ErrorCodeInvalidRequest, "invalid email")
	}
	return email, nil
}

func NormalizeNickname(s string) (string, error) {
	nick := strings.TrimSpace(s)
	n := utf8.RuneCountInString(nick)
	if n < 2 || n > 32 {
		return "", errorx.Errorf(errorx.ErrorCodeInvalidRequest, "nickname must be 2-32 characters")
	}
	for _, r := range nick {
		if unicode.IsControl(r) {
			return "", errorx.Errorf(errorx.ErrorCodeInvalidRequest, "nickname contains invalid characters")
		}
	}
	return nick, nil
}

func CheckPassword(pw string) error {
	if !security.ValidatePasswordPolicy(pw) {
		return errorx.Errorf(apierr.CodeWeakPassword, "password must be 8-128 characters with letters and digits")
	}
	return nil
}
