package keygen

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateCreatesEverySecretAndKeepsExistingOnes(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "internal.token"), []byte("kept\n"), 0o644))

	require.NoError(t, Generate(dir, io.Discard))

	for _, name := range []string{
		"auth-jwt.key", "auth-jwt.pub", "admin-jwt.key", "admin-jwt.pub", "game-jwt.key", "game-jwt.pub",
		"totp.key", "admin-totp.key", "admin-bootstrap.totp", "internal.token", "payment-mock.key",
		"provider-secrets.key", "provider-slotdemo.key",
		"nats-game.password", "nats-platform.password", "nats-admin.password", "nats-nack.nkey", "nats-nack.pub",
	} {
		assert.FileExists(t, filepath.Join(dir, name))
	}
	b, err := os.ReadFile(filepath.Join(dir, "internal.token"))
	require.NoError(t, err)
	assert.Equal(t, "kept\n", string(b))
	pw, err := os.ReadFile(filepath.Join(dir, "nats-game.password"))
	require.NoError(t, err)
	assert.Regexp(t, `^[0-9a-f]{48}$`, string(pw), "no line end: read from an environment variable whole")
}
