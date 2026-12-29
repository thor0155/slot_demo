// Package mails sends the auth service's emails over SMTP (Mailpit in
// development), in the language of the player's account: the texts are in
// locales/<lang>.json (docs/01-auth-service.md#email).
package mails

import (
	"context"
	"net/mail"
	"time"

	"slotdemo/auth/internal/config"

	"github.com/cockroachdb/errors"
	gomail "github.com/wneessen/go-mail"
	"go.uber.org/zap"
)

// Sender mails a player in lang, the language of their account (Lang
// makes any tag a supported one).
type Sender interface {
	SendVerifyCode(ctx context.Context, to, lang, code string, ttl time.Duration) error
	SendResetCode(ctx context.Context, to, lang, code string, ttl time.Duration) error
	// SendRecoveryCodeUsed tells the player a recovery code was used: to
	// sign in, with left codes left (negative when unknown), or, with
	// totpOff, to turn TOTP off.
	SendRecoveryCodeUsed(ctx context.Context, to, lang string, left int, totpOff bool) error
	// SendTOTPReplaced tells the player the authenticator was replaced
	// after a recovery-code sign-in.
	SendTOTPReplaced(ctx context.Context, to, lang string) error
	// SendTOTPReset tells the player support turned two-step verification off.
	SendTOTPReset(ctx context.Context, to, lang string) error
	// SendTOTPResetRequested tells the player a TOTP reset was asked for
	// from the sign-in page, from ip, taking effect at due.
	SendTOTPResetRequested(ctx context.Context, to, lang string, due time.Time, ip string) error
	// SendTOTPResetCancelled tells the player the request was cancelled.
	SendTOTPResetCancelled(ctx context.Context, to, lang string) error
	// SendTOTPResetDone tells the player the request took effect.
	SendTOTPResetDone(ctx context.Context, to, lang string) error
}

type SMTPMailer struct {
	cfg     config.SMTPConfig
	options []gomail.Option
	texts   *texts
	logger  *zap.Logger
}

func NewMailer(cfg *config.Config, logger *zap.Logger) (*SMTPMailer, error) {
	t, err := newTexts()
	if err != nil {
		return nil, errors.Wrap(err, "load mail texts")
	}
	if _, err := mail.ParseAddress(cfg.SMTP.From); err != nil {
		return nil, errors.Wrapf(err, "invalid smtp from %q", cfg.SMTP.From)
	}
	opts, err := clientOptions(cfg.SMTP)
	if err != nil {
		return nil, err
	}
	return &SMTPMailer{cfg: cfg.SMTP, options: opts, texts: t, logger: logger.Named("mailer")}, nil
}

func (m *SMTPMailer) SendVerifyCode(ctx context.Context, to, lang, code string, ttl time.Duration) error {
	return m.mail(ctx, to, lang, "verify", "verify.body", codeData(code, ttl), nil)
}

func (m *SMTPMailer) SendResetCode(ctx context.Context, to, lang, code string, ttl time.Duration) error {
	return m.mail(ctx, to, lang, "reset", "reset.body", codeData(code, ttl), nil)
}

func (m *SMTPMailer) SendRecoveryCodeUsed(ctx context.Context, to, lang string, left int, totpOff bool) error {
	switch {
	case totpOff:
		return m.mail(ctx, to, lang, "recoveryUsed", "recoveryUsed.totpOff", nil, nil)
	case left >= 0:
		return m.mail(ctx, to, lang, "recoveryUsed", "recoveryUsed.signInLeft", nil, left)
	default:
		return m.mail(ctx, to, lang, "recoveryUsed", "recoveryUsed.signIn", nil, nil)
	}
}

func (m *SMTPMailer) SendTOTPReplaced(ctx context.Context, to, lang string) error {
	return m.mail(ctx, to, lang, "totpReplaced", "totpReplaced.body", nil, nil)
}

func (m *SMTPMailer) SendTOTPReset(ctx context.Context, to, lang string) error {
	return m.mail(ctx, to, lang, "totpReset", "totpReset.body", nil, nil)
}

func (m *SMTPMailer) SendTOTPResetRequested(ctx context.Context, to, lang string, due time.Time, ip string) error {
	data := map[string]any{"IP": ip, "Due": due.UTC().Format("2006-01-02 15:04 UTC")}
	return m.mail(ctx, to, lang, "totpResetRequested", "totpResetRequested.body", data, nil)
}

func (m *SMTPMailer) SendTOTPResetCancelled(ctx context.Context, to, lang string) error {
	return m.mail(ctx, to, lang, "totpResetCancelled", "totpResetCancelled.body", nil, nil)
}

func (m *SMTPMailer) SendTOTPResetDone(ctx context.Context, to, lang string) error {
	return m.mail(ctx, to, lang, "totpResetDone", "totpResetDone.body", nil, nil)
}

func codeData(code string, ttl time.Duration) map[string]any {
	return map[string]any{"Code": code, "Minutes": int(ttl.Minutes())}
}

// mail sends the mail whose subject is <kind>.subject and whose body is
// message body, in lang.
func (m *SMTPMailer) mail(ctx context.Context, to, lang, kind, body string, data map[string]any, count any) error {
	subject, text, err := m.compose(lang, kind, body, data, count)
	if err != nil {
		return err
	}
	return m.send(ctx, to, subject, text)
}

func (m *SMTPMailer) compose(lang, kind, body string, data map[string]any, count any) (subject, text string, err error) {
	if subject, err = m.texts.text(lang, kind+".subject", nil, nil); err != nil {
		return "", "", errors.Wrapf(err, "mail subject %s in %s", kind, lang)
	}
	if text, err = m.texts.text(lang, body, data, count); err != nil {
		return "", "", errors.Wrapf(err, "mail %s in %s", body, lang)
	}
	return subject, text, nil
}

// send hands the mail to the SMTP server (github.com/wneessen/go-mail, which
// adds Date and Message-ID), within ctx. A client per mail: a go-mail
// Client holds its connection's state.
func (m *SMTPMailer) send(ctx context.Context, to, subject, body string) error {
	msg := gomail.NewMsg()
	if err := msg.From(m.cfg.From); err != nil {
		return errors.Wrapf(err, "invalid smtp from %q", m.cfg.From)
	}
	if err := msg.To(to); err != nil {
		return errors.WithStack(err)
	}
	msg.Subject(subject)
	msg.SetBodyString(gomail.TypeTextPlain, body)
	c, err := gomail.NewClient(m.cfg.Host, m.options...)
	if err != nil {
		return errors.WithStack(err)
	}
	if err := c.DialAndSendWithContext(ctx, msg); err != nil {
		return errors.Wrapf(err, "send mail through %s:%d", m.cfg.Host, m.cfg.Port)
	}
	return nil
}

// clientOptions turns the config into go-mail's options; an unknown TLS
// setting fails at start, not at the first mail.
func clientOptions(cfg config.SMTPConfig) ([]gomail.Option, error) {
	opts := []gomail.Option{gomail.WithPort(cfg.Port), gomail.WithTimeout(cfg.Timeout)}
	switch cfg.TLS {
	case "", "mandatory":
		opts = append(opts, gomail.WithTLSPolicy(gomail.TLSMandatory))
	case "opportunistic":
		opts = append(opts, gomail.WithTLSPolicy(gomail.TLSOpportunistic))
	case "implicit":
		opts = append(opts, gomail.WithSSL())
	case "none":
		opts = append(opts, gomail.WithTLSPolicy(gomail.NoTLS))
	default:
		return nil, errors.Newf("smtp tls %q: want mandatory, opportunistic, implicit or none", cfg.TLS)
	}
	if cfg.Username != "" {
		// the strongest mechanism the server offers
		opts = append(opts, gomail.WithSMTPAuth(gomail.SMTPAuthAutoDiscover),
			gomail.WithUsername(cfg.Username), gomail.WithPassword(cfg.Password))
	}
	return opts, nil
}
