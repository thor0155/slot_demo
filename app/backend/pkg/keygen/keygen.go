// Package keygen holds the project's secrets as files: which ones the
// services read and how each is made, with go-framework's security/keygen.
// cmd/keygen applies them to <repo>/.secrets, the development secrets of
// docker compose and go run; cmd/k8ssecrets to a scratch directory, the
// first values of a new Kubernetes cluster. Existing files are kept, so it is
// safe to run repeatedly.
package keygen

import (
	"io"
	"os"

	"github.com/cockroachdb/errors"
	fwkeygen "github.com/thor0155/go-framework/security/keygen"
)

// Generate creates in dir each of the project's secrets that is not there
// yet, and names each file it creates on log.
func Generate(dir string, log io.Writer) error {
	g, err := fwkeygen.NewFileGenerator(dir, fwkeygen.WithLog(log))
	if err != nil {
		return err
	}
	// 0755: the containers' non-root user must enter the mounted directory,
	// which an earlier version created 0700
	if err := os.Chmod(dir, 0o755); err != nil {
		return errors.WithStack(err)
	}
	steps := []func() error{
		// the sessions' JWT key pairs: auth's players, admin's admins, game's
		func() error { return g.ApplyEd25519Pair("auth-jwt") },
		func() error { return g.ApplyEd25519Pair("admin-jwt") },
		func() error { return g.ApplyEd25519Pair("game-jwt") },
		// AES-256-GCM keys of the players' and the admins' TOTP secrets
		func() error { return g.ApplyRandomSecret("totp.key", 32) },
		func() error { return g.ApplyRandomSecret("admin-totp.key", 32) },
		// the first super admin's TOTP secret, so tests can sign in
		func() error { return g.ApplyTOTPSecret("admin-bootstrap.totp") },
		// the services' shared internal token
		func() error { return g.ApplyRandomSecret("internal.token", 32) },
		func() error { return g.ApplyRandomSecret("payment-mock.key", 32) },
		// platform's AES-256-GCM key of the providers' API secrets, and the
		// API secret of our own game provider (game, onboarding)
		func() error { return g.ApplyRandomSecret("provider-secrets.key", 32) },
		func() error { return g.ApplyRandomSecret("provider-slotdemo.key", 32) },
		// NATS on Kubernetes: a password per service that connects, and
		// NACK's NKEY (the server keeps only its public key)
		func() error { return g.ApplyNATSPassword("nats-game.password") },
		func() error { return g.ApplyNATSPassword("nats-platform.password") },
		func() error { return g.ApplyNATSPassword("nats-admin.password") },
		func() error { return g.ApplyNATSUserNKey("nats-nack") },
	}
	for _, apply := range steps {
		if err := apply(); err != nil {
			return err
		}
	}
	return nil
}
