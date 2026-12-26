// Package keygen creates the project's secrets as files in a directory: the
// development secrets of docker compose and go run (cmd/keygen, into
// <repo>/.secrets), and the first values of a new Kubernetes cluster
// (cmd/k8ssecrets, into a scratch directory). Existing files are kept, so it
// is safe to run repeatedly.
package keygen

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/cockroachdb/errors"
	"github.com/nats-io/nkeys"
	"github.com/thor0155/go-framework/security"
)

// Generate creates in dir each secret that is not there yet, and names each
// file it creates on log.
func Generate(dir string, log io.Writer) error {
	// 0755, like the files' 0644 below: the containers' non-root user must
	// enter the mounted directory to read them. Chmod too, for a directory an
	// earlier version created 0700.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errors.WithStack(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		return errors.WithStack(err)
	}
	g := generator{dir: dir, log: log}
	for _, name := range []string{"auth-jwt", "admin-jwt", "game-jwt"} {
		g.ed25519Pair(name)
	}
	g.randomSecret("totp.key", 32)       // AES-256-GCM key for TOTP secrets
	g.randomSecret("admin-totp.key", 32) // the same, for admins' TOTP secrets (admin)
	g.totpSecret("admin-bootstrap.totp") // the first super admin's TOTP secret, so tests can sign in
	g.randomSecret("internal.token", 32) // service-to-service shared secret
	g.randomSecret("payment-mock.key", 32)
	g.randomSecret("provider-secrets.key", 32)  // AES-256-GCM key for provider API secrets (platform)
	g.randomSecret("provider-slotdemo.key", 32) // the API secret of our own game provider (game, onboarding)
	// NATS on Kubernetes: a password per service that connects, and NACK's
	// NKEY (the server keeps only its public key)
	for _, name := range []string{"game", "platform", "admin"} {
		g.natsPassword("nats-" + name + ".password")
	}
	g.natsUserNKey("nats-nack")
	return g.err
}

// generator stops at the first error: each step after it does nothing.
type generator struct {
	dir string
	log io.Writer
	err error
}

func (g *generator) ed25519Pair(name string) {
	priv := filepath.Join(g.dir, name+".key")
	pub := filepath.Join(g.dir, name+".pub")
	if g.err != nil || (exists(priv) && exists(pub)) {
		return
	}
	pk, sk, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		g.err = errors.WithStack(err)
		return
	}
	skDER, err := x509.MarshalPKCS8PrivateKey(sk)
	if err != nil {
		g.err = errors.WithStack(err)
		return
	}
	pkDER, err := x509.MarshalPKIXPublicKey(pk)
	if err != nil {
		g.err = errors.WithStack(err)
		return
	}
	g.write(priv, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: skDER}))
	g.write(pub, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pkDER}))
	g.created(priv, pub)
}

func (g *generator) randomSecret(name string, n int) {
	path := filepath.Join(g.dir, name)
	if g.err != nil || exists(path) {
		return
	}
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		g.err = errors.WithStack(err)
		return
	}
	g.write(path, []byte(base64.StdEncoding.EncodeToString(b)+"\n"))
	g.created(path)
}

// natsPassword writes a random NATS password: hex, without a line end, since
// the server and the services read it from an environment variable whole.
func (g *generator) natsPassword(name string) {
	path := filepath.Join(g.dir, name)
	if g.err != nil || exists(path) {
		return
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		g.err = errors.WithStack(err)
		return
	}
	g.write(path, []byte(hex.EncodeToString(b)))
	g.created(path)
}

// natsUserNKey writes a NATS user NKEY: its seed (name.nkey), which the
// client signs in with, and its public key (name.pub, without a line end:
// the server's config reads it from an environment variable).
func (g *generator) natsUserNKey(name string) {
	seedPath := filepath.Join(g.dir, name+".nkey")
	pubPath := filepath.Join(g.dir, name+".pub")
	if g.err != nil || (exists(seedPath) && exists(pubPath)) {
		return
	}
	kp, err := nkeys.CreateUser()
	if err != nil {
		g.err = errors.WithStack(err)
		return
	}
	seed, err := kp.Seed()
	if err != nil {
		g.err = errors.WithStack(err)
		return
	}
	pub, err := kp.PublicKey()
	if err != nil {
		g.err = errors.WithStack(err)
		return
	}
	g.write(seedPath, append(seed, '\n'))
	g.write(pubPath, []byte(pub))
	g.created(seedPath, pubPath)
}

// totpSecret writes a new TOTP secret (base32), as an authenticator holds it.
func (g *generator) totpSecret(name string) {
	path := filepath.Join(g.dir, name)
	if g.err != nil || exists(path) {
		return
	}
	s, err := security.NewTOTPSecret()
	if err != nil {
		g.err = err
		return
	}
	g.write(path, []byte(s+"\n"))
	g.created(path)
}

func (g *generator) write(path string, data []byte) {
	if g.err != nil {
		return
	}
	// 0644: containers run as a non-root user and must read the mounted files.
	if err := os.WriteFile(path, data, 0o644); err != nil {
		g.err = errors.WithStack(err)
	}
}

func (g *generator) created(paths ...string) {
	if g.err != nil {
		return
	}
	args := make([]any, 0, len(paths)+1)
	args = append(args, "created")
	for _, p := range paths {
		args = append(args, p)
	}
	_, _ = fmt.Fprintln(g.log, args...)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
