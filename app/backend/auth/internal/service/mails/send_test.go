package mails

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"slotdemo/auth/internal/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"go.uber.org/zap"
)

// mailpit starts the development inbox, which speaks no TLS, and returns
// its SMTP port and its API's base URL.
func mailpit(t *testing.T) (int, string) {
	t.Helper()
	ctx := context.Background()
	c, err := testcontainers.Run(ctx, "axllent/mailpit:v1.35",
		testcontainers.WithExposedPorts("1025/tcp", "8025/tcp"),
		testcontainers.WithWaitStrategy(wait.ForHTTP("/livez").WithPort("8025/tcp").WithStartupTimeout(time.Minute)))
	testcontainers.CleanupContainer(t, c)
	require.NoError(t, err)
	smtp, err := c.PortEndpoint(ctx, "1025/tcp", "")
	require.NoError(t, err)
	_, port, err := net.SplitHostPort(smtp)
	require.NoError(t, err)
	n, err := strconv.Atoi(port)
	require.NoError(t, err)
	api, err := c.PortEndpoint(ctx, "8025/tcp", "http")
	require.NoError(t, err)
	return n, api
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
		From: "SlotDemo <noreply@slotdemo.local>", Timeout: 5 * time.Second, TLS: tls}}
}

// A mail through Mailpit: its subject and text in UTF-8, the sender, and
// the Date and Message-ID headers that go-mail adds.
func TestSendThroughMailpit(t *testing.T) {
	port, api := mailpit(t)
	m, err := NewMailer(smtpConfig(port, "none"), zap.NewNop())
	require.NoError(t, err)
	require.NoError(t, m.send(context.Background(), "ann@example.com", "SlotDemo：驗證碼", "您的驗證碼是 123456"))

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
	assert.Equal(t, "SlotDemo：驗證碼", got.Subject)
	assert.Equal(t, "noreply@slotdemo.local", got.From.Address)
	assert.Equal(t, "SlotDemo", got.From.Name)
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
	assert.Error(t, m.send(context.Background(), "ann@example.com", "subject", "text"))

	var list struct{ Messages []struct{ ID string } }
	getJSON(t, api+"/api/v1/messages", &list)
	assert.Empty(t, list.Messages, "nothing sent in the clear")
}

func TestUnknownTLSFailsAtStart(t *testing.T) {
	_, err := NewMailer(smtpConfig(1025, "maybe"), zap.NewNop())
	assert.Error(t, err)
}
