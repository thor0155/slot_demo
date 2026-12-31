package mails

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"slotdemo/auth/internal/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"go.uber.org/zap"
)

// The development inbox, which speaks no TLS: one container for the
// package, started by the first test that needs it (testenv has no Mailpit).
var (
	mailpitOnce sync.Once
	mailpitC    testcontainers.Container
	mailpitPort int
	mailpitAPI  string
	mailpitErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if mailpitC != nil {
		_ = mailpitC.Terminate(context.Background())
	}
	os.Exit(code)
}

// mailpit returns the SMTP port and the API's base URL of the inbox, emptied.
// Like testenv's containers, it skips with -short or without Docker.
func mailpit(t *testing.T) (int, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test skipped in -short mode")
	}
	testcontainers.SkipIfProviderIsNotHealthy(t)
	mailpitOnce.Do(func() {
		ctx := context.Background()
		mailpitC, mailpitErr = testcontainers.Run(ctx, "axllent/mailpit:v1.35",
			testcontainers.WithExposedPorts("1025/tcp", "8025/tcp"),
			testcontainers.WithWaitStrategy(wait.ForHTTP("/livez").WithPort("8025/tcp").WithStartupTimeout(time.Minute)))
		if mailpitErr != nil {
			return
		}
		var smtp, port string
		if smtp, mailpitErr = mailpitC.PortEndpoint(ctx, "1025/tcp", ""); mailpitErr != nil {
			return
		}
		if _, port, mailpitErr = net.SplitHostPort(smtp); mailpitErr != nil {
			return
		}
		if mailpitPort, mailpitErr = strconv.Atoi(port); mailpitErr != nil {
			return
		}
		mailpitAPI, mailpitErr = mailpitC.PortEndpoint(ctx, "8025/tcp", "http")
	})
	require.NoError(t, mailpitErr)
	req, err := http.NewRequest(http.MethodDelete, mailpitAPI+"/api/v1/messages", nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode, "empty the inbox")
	return mailpitPort, mailpitAPI
}

func getJSON(t *testing.T, url string, v any) {
	t.Helper()
	resp, err := http.Get(url) //nolint:noctx // a test against a local container
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.NoError(t, json.NewDecoder(resp.Body).Decode(v))
}

func smtpConfig(port int, tls string) *config.Config {
	return &config.Config{SMTP: config.SMTPConfig{Host: "localhost", Port: port,
		From: "Spinstack <noreply@slotdemo.local>", Timeout: 5 * time.Second, TLS: tls}}
}

// A mail through Mailpit: its subject and text in UTF-8, the sender, and
// the Date and Message-ID headers that go-mail adds.
func TestSendThroughMailpit(t *testing.T) {
	port, api := mailpit(t)
	m, err := NewMailer(smtpConfig(port, "none"), zap.NewNop())
	require.NoError(t, err)
	require.NoError(t, m.send(context.Background(), "ann@example.com", "Spinstack：驗證碼", "您的驗證碼是 123456"))

	var list struct {
		Messages []struct {
			ID      string
			Subject string
			From    struct{ Address, Name string }
			To      []struct{ Address string }
		}
	}
	getJSON(t, api+"/api/v1/messages", &list)
	require.Len(t, list.Messages, 1)
	got := list.Messages[0]
	assert.Equal(t, "Spinstack：驗證碼", got.Subject)
	assert.Equal(t, "noreply@slotdemo.local", got.From.Address)
	assert.Equal(t, "Spinstack", got.From.Name)
	require.Len(t, got.To, 1)
	assert.Equal(t, "ann@example.com", got.To[0].Address)

	var msg struct{ Text string }
	getJSON(t, api+"/api/v1/message/"+got.ID, &msg)
	assert.Contains(t, msg.Text, "您的驗證碼是 123456")
	var headers map[string][]string
	getJSON(t, api+"/api/v1/message/"+got.ID+"/headers", &headers)
	assert.NotEmpty(t, headers["Date"])
	assert.NotEmpty(t, headers["Message-Id"])
}

// The default: a server without STARTTLS gets no mail, rather than one in
// the clear.
func TestSendRequiresTLS(t *testing.T) {
	port, api := mailpit(t)
	m, err := NewMailer(smtpConfig(port, "mandatory"), zap.NewNop())
	require.NoError(t, err)
	// refused for want of STARTTLS, not for any other failure (a wrong port, say)
	require.ErrorContains(t, m.send(context.Background(), "ann@example.com", "subject", "text"), "does not support STARTTLS")

	var list struct{ Messages []struct{ ID string } }
	getJSON(t, api+"/api/v1/messages", &list)
	assert.Empty(t, list.Messages, "nothing sent in the clear")
}

func TestUnknownTLSFailsAtStart(t *testing.T) {
	_, err := NewMailer(smtpConfig(1025, "maybe"), zap.NewNop())
	assert.Error(t, err)
}
