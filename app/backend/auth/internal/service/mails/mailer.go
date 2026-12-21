// Package mails sends the auth service's emails over SMTP (Mailpit in development).
package mails

import (
	"bytes"
	"context"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"time"

	"slotdemo/auth/internal/config"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"go.uber.org/zap"
)

var ProvideSet = wire.NewSet(NewMailer, wire.Bind(new(Sender), new(*SMTPMailer)))

type Sender interface {
	SendVerifyCode(ctx context.Context, to, code string, ttl time.Duration) error
	SendResetCode(ctx context.Context, to, code string, ttl time.Duration) error
	SendAlreadyRegistered(ctx context.Context, to string) error
	// SendRecoveryCodeUsed tells the player a recovery code was used: to
	// sign in, with left codes left (negative when unknown), or, with
	// totpOff, to turn TOTP off.
	SendRecoveryCodeUsed(ctx context.Context, to string, left int, totpOff bool) error
	// SendTOTPReplaced tells the player the authenticator was replaced
	// after a recovery-code sign-in.
	SendTOTPReplaced(ctx context.Context, to string) error
	// SendTOTPReset tells the player support turned two-step verification off.
	SendTOTPReset(ctx context.Context, to string) error
	// SendTOTPResetRequested tells the player a TOTP reset was asked for
	// from the sign-in page, from ip, taking effect at due.
	SendTOTPResetRequested(ctx context.Context, to string, due time.Time, ip string) error
	// SendTOTPResetCancelled tells the player the request was cancelled.
	SendTOTPResetCancelled(ctx context.Context, to string) error
	// SendTOTPResetDone tells the player the request took effect.
	SendTOTPResetDone(ctx context.Context, to string) error
}

type SMTPMailer struct {
	cfg    config.SMTPConfig
	logger *zap.Logger
}

func NewMailer(cfg *config.Config, logger *zap.Logger) *SMTPMailer {
	return &SMTPMailer{cfg: cfg.SMTP, logger: logger.Named("mailer")}
}

func (m *SMTPMailer) SendVerifyCode(ctx context.Context, to, code string, ttl time.Duration) error {
	return m.send(ctx, to, "SlotDemo 驗證碼 / Verification code",
		fmt.Sprintf("您的註冊驗證碼：%s\n%d 分鐘內有效。\n\nYour verification code: %s\nIt expires in %d minutes.\n",
			code, int(ttl.Minutes()), code, int(ttl.Minutes())))
}

func (m *SMTPMailer) SendResetCode(ctx context.Context, to, code string, ttl time.Duration) error {
	return m.send(ctx, to, "SlotDemo 重設密碼 / Password reset",
		fmt.Sprintf("您的重設密碼驗證碼：%s\n%d 分鐘內有效。若非本人操作請忽略此信。\n\nYour password reset code: %s\nIt expires in %d minutes. Ignore this mail if you did not ask for it.\n",
			code, int(ttl.Minutes()), code, int(ttl.Minutes())))
}

func (m *SMTPMailer) SendAlreadyRegistered(ctx context.Context, to string) error {
	return m.send(ctx, to, "SlotDemo 帳號已存在 / Account already exists",
		"有人嘗試以此 Email 註冊，但帳號已經存在。如需登入請使用「忘記密碼」。\n\n"+
			"Someone tried to register with this email, but the account already exists. Use \"forgot password\" if you cannot log in.\n")
}

func (m *SMTPMailer) SendRecoveryCodeUsed(ctx context.Context, to string, left int, totpOff bool) error {
	const subject = "SlotDemo 已使用救援碼 / A recovery code was used"
	if totpOff {
		return m.send(ctx, to, subject,
			"您的帳號剛以一組救援碼停用了 TOTP 兩步驟驗證，其餘救援碼已一併作廢。若非本人操作，請立即變更密碼並重新啟用 TOTP。\n\n"+
				"A recovery code was just used to turn off TOTP on your account; the other codes no longer work. If it was not you, change your password and turn TOTP back on now.\n")
	}
	zh, en := "", ""
	if left >= 0 {
		zh = fmt.Sprintf("剩餘 %d 組救援碼。", left)
		en = fmt.Sprintf(" %d recovery codes are left.", left)
	}
	return m.send(ctx, to, subject,
		"您的帳號剛以一組 TOTP 救援碼登入。"+zh+"若非本人操作，請立即變更密碼並重新產生救援碼。\n\n"+
			"A TOTP recovery code was just used to sign in to your account."+en+" If it was not you, change your password and issue new recovery codes now.\n")
}

func (m *SMTPMailer) SendTOTPReplaced(ctx context.Context, to string) error {
	return m.send(ctx, to, "SlotDemo 已更換驗證器 / Your authenticator was replaced",
		"您的帳號在以救援碼登入後，已更換為新的 TOTP 驗證器，舊的驗證器與救援碼已作廢。若非本人操作，請立即變更密碼並聯絡客服。\n\n"+
			"After a sign-in with a recovery code, your account was set up with a new TOTP authenticator; the old one and the old recovery codes no longer work. If it was not you, change your password and contact support now.\n")
}

func (m *SMTPMailer) SendTOTPReset(ctx context.Context, to string) error {
	return m.send(ctx, to, "SlotDemo 已關閉兩步驟驗證 / Two-step verification was turned off",
		"客服已依您的申請，在核對身分後關閉您帳號的兩步驟驗證，所有裝置都已登出，救援碼也已作廢。登入後請到安全設定重新開啟。若您沒有提出申請，請立即變更密碼並聯絡客服。\n\n"+
			"At your request, and after checking who you are, support turned two-step verification off on your account. Every device was signed out and the recovery codes no longer work. Sign in and turn it on again in the security settings. If you did not ask for this, change your password and contact support now.\n")
}

func (m *SMTPMailer) SendTOTPResetRequested(ctx context.Context, to string, due time.Time, ip string) error {
	when := due.UTC().Format("2006-01-02 15:04 UTC")
	return m.send(ctx, to, "SlotDemo 申請關閉兩步驟驗證 / Request to turn off two-step verification",
		fmt.Sprintf("有人從登入頁（IP %s）申請關閉您帳號的兩步驟驗證。若無人取消，將於 %s 之後的第一次密碼登入時生效，屆時救援碼作廢、所有裝置登出。\n"+
			"若不是您：請用驗證器登入，到安全設定取消這項申請，並變更密碼。\n\n"+
			"Someone asked on the sign-in page (IP %s) to turn off two-step verification on your account. Unless it is cancelled, it takes effect at the first password sign-in after %s; then the recovery codes stop working and every device is signed out.\n"+
			"If it was not you: sign in with your authenticator, cancel the request in the security settings, and change your password.\n",
			ip, when, ip, when))
}

func (m *SMTPMailer) SendTOTPResetCancelled(ctx context.Context, to string) error {
	return m.send(ctx, to, "SlotDemo 已取消關閉兩步驟驗證 / Two-step verification reset cancelled",
		"關閉兩步驟驗證的申請已取消，兩步驟驗證維持開啟。\n\n"+
			"The request to turn off two-step verification was cancelled; two-step verification stays on.\n")
}

func (m *SMTPMailer) SendTOTPResetDone(ctx context.Context, to string) error {
	return m.send(ctx, to, "SlotDemo 已關閉兩步驟驗證 / Two-step verification was turned off",
		"依您在登入頁提出的申請，等待期滿後已關閉您帳號的兩步驟驗證，救援碼已作廢，其他裝置都已登出。請到安全設定重新開啟。若您沒有提出申請，請立即變更密碼並重新開啟兩步驟驗證。\n\n"+
			"As asked on the sign-in page, and after the wait, two-step verification was turned off on your account. The recovery codes no longer work and every other device was signed out. Turn it on again in the security settings. If you did not ask for this, change your password and turn two-step verification back on now.\n")
}

func (m *SMTPMailer) send(ctx context.Context, to, subject, body string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	addr := net.JoinHostPort(m.cfg.Host, strconv.Itoa(m.cfg.Port))
	conn, err := net.DialTimeout("tcp", addr, m.cfg.Timeout)
	if err != nil {
		return errors.Wrapf(err, "dial smtp %s", addr)
	}
	_ = conn.SetDeadline(time.Now().Add(m.cfg.Timeout))
	c, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		conn.Close()
		return errors.WithStack(err)
	}
	defer c.Close()

	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(nil); err != nil {
			return errors.WithStack(err)
		}
	}
	if m.cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, m.cfg.Host)); err != nil {
			return errors.WithStack(err)
		}
	}
	from, err := mail.ParseAddress(m.cfg.From)
	if err != nil {
		return errors.Wrapf(err, "invalid smtp from %q", m.cfg.From)
	}
	if err := c.Mail(from.Address); err != nil {
		return errors.WithStack(err)
	}
	if err := c.Rcpt(to); err != nil {
		return errors.WithStack(err)
	}
	w, err := c.Data()
	if err != nil {
		return errors.WithStack(err)
	}
	var msg bytes.Buffer
	fmt.Fprintf(&msg, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\n", from.String(), to, mime.QEncoding.Encode("UTF-8", subject))
	fmt.Fprintf(&msg, "Content-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s", body)
	if _, err := w.Write(msg.Bytes()); err != nil {
		return errors.WithStack(err)
	}
	if err := w.Close(); err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(c.Quit())
}
