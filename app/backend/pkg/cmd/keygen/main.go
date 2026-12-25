// Command keygen creates the development secrets under a directory (default
// ../../.secrets relative to app/backend, i.e. <repo>/.secrets). Existing files
// are kept, so it is safe to run repeatedly. Never use these in production.
//
//	go run ./pkg/cmd/keygen -dir ../../.secrets
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/nats-io/nkeys"
	"github.com/thor0155/go-framework/security"
)

func main() {
	dir := flag.String("dir", "../../.secrets", "output directory")
	flag.Parse()
	// 0755, like the files' 0644 below: the containers' non-root user must
	// enter the mounted directory to read them. Chmod too, for a directory an
	// earlier version created 0700.
	must(os.MkdirAll(*dir, 0o755))
	must(os.Chmod(*dir, 0o755))

	for _, name := range []string{"auth-jwt", "admin-jwt", "game-jwt"} {
		ed25519Pair(*dir, name)
	}
	randomSecret(*dir, "totp.key", 32)       // AES-256-GCM key for TOTP secrets
	randomSecret(*dir, "admin-totp.key", 32) // the same, for admins' TOTP secrets (admin)
	totpSecret(*dir, "admin-bootstrap.totp") // the first super admin's TOTP secret, so tests can sign in
	randomSecret(*dir, "internal.token", 32) // service-to-service shared secret
	randomSecret(*dir, "payment-mock.key", 32)
	randomSecret(*dir, "provider-secrets.key", 32)  // AES-256-GCM key for provider API secrets (platform)
	randomSecret(*dir, "provider-slotdemo.key", 32) // the API secret of our own game provider (game, onboarding)
	// NATS on Kubernetes: a password per service that connects, and NACK's
	// NKEY (the server keeps only its public key)
	for _, name := range []string{"game", "platform", "admin"} {
		natsPassword(*dir, "nats-"+name+".password")
	}
	natsUserNKey(*dir, "nats-nack")
	fmt.Println("secrets ready in", *dir)
}

func ed25519Pair(dir, name string) {
	priv := filepath.Join(dir, name+".key")
	pub := filepath.Join(dir, name+".pub")
	if exists(priv) && exists(pub) {
		return
	}
	pk, sk, err := ed25519.GenerateKey(rand.Reader)
	must(err)
	skDER, err := x509.MarshalPKCS8PrivateKey(sk)
	must(err)
	pkDER, err := x509.MarshalPKIXPublicKey(pk)
	must(err)
	write(priv, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: skDER}))
	write(pub, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pkDER}))
	fmt.Println("created", priv, pub)
}

func randomSecret(dir, name string, n int) {
	path := filepath.Join(dir, name)
	if exists(path) {
		return
	}
	b := make([]byte, n)
	_, err := rand.Read(b)
	must(err)
	write(path, []byte(base64.StdEncoding.EncodeToString(b)+"\n"))
	fmt.Println("created", path)
}

// natsPassword writes a random NATS password: hex, without a line end, since
// the server and the services read it from an environment variable whole.
func natsPassword(dir, name string) {
	path := filepath.Join(dir, name)
	if exists(path) {
		return
	}
	b := make([]byte, 24)
	_, err := rand.Read(b)
	must(err)
	write(path, []byte(hex.EncodeToString(b)))
	fmt.Println("created", path)
}

// natsUserNKey writes a NATS user NKEY: its seed (name.nkey), which the
// client signs in with, and its public key (name.pub, without a line end:
// the server's config reads it from an environment variable).
func natsUserNKey(dir, name string) {
	seedPath := filepath.Join(dir, name+".nkey")
	pubPath := filepath.Join(dir, name+".pub")
	if exists(seedPath) && exists(pubPath) {
		return
	}
	kp, err := nkeys.CreateUser()
	must(err)
	seed, err := kp.Seed()
	must(err)
	pub, err := kp.PublicKey()
	must(err)
	write(seedPath, append(seed, '\n'))
	write(pubPath, []byte(pub))
	fmt.Println("created", seedPath, pubPath)
}

// totpSecret writes a new TOTP secret (base32), as an authenticator holds it.
func totpSecret(dir, name string) {
	path := filepath.Join(dir, name)
	if exists(path) {
		return
	}
	s, err := security.NewTOTPSecret()
	must(err)
	write(path, []byte(s+"\n"))
	fmt.Println("created", path)
}

func write(path string, data []byte) {
	// 0644: containers run as a non-root user and must read the mounted files.
	// These are development secrets only.
	must(os.WriteFile(path, data, 0o644))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
