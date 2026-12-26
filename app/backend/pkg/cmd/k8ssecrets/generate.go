package main

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"slices"

	"slotdemo/pkg/keygen"

	"github.com/cockroachdb/errors"
)

// fromKeygen are the Secrets' keys whose new values are keygen's files, by
// Secret and key; a Secret not listed takes the file of the key's name
// (app-secrets, mounted at /secrets as .secrets/ is in compose). Every other
// key is a password.
var fromKeygen = map[string]map[string]string{
	"nats-auth": {
		"game-password":     "nats-game.password",
		"platform-password": "nats-platform.password",
		"admin-password":    "nats-admin.password",
		"nack-public-key":   "nats-nack.pub",
	},
	"nack-nkey": {"nack.nkey": "nats-nack.nkey"},
}

// passwords are the Secrets made of passwords alone.
var passwords = []string{"mysql-secret", "redis-secret", "admin-bootstrap"}

// generate returns new values for the Secrets, by Infisical secret name.
// keygen writes its files into a scratch directory, removed at the end:
// keys/ in one only its user may enter (0700), since keygen makes its
// directory and files readable by all (for compose's containers).
func generate(secrets []secret) (map[string]string, error) {
	parent, err := os.MkdirTemp("", "k8ssecrets-")
	if err != nil {
		return nil, errors.WithStack(err)
	}
	defer func() { _ = os.RemoveAll(parent) }()
	dir := filepath.Join(parent, "keys")
	needKeys := false
	for _, s := range secrets {
		if !slices.Contains(passwords, s.name) {
			needKeys = true
		}
	}
	if needKeys {
		if err := keygen.Generate(dir, io.Discard); err != nil {
			return nil, err
		}
	}
	values := map[string]string{}
	for _, s := range secrets {
		for _, k := range s.keys {
			if slices.Contains(passwords, s.name) {
				pw, err := password()
				if err != nil {
					return nil, err
				}
				values[k.remote] = pw
				continue
			}
			file := k.key
			if m, ok := fromKeygen[s.name]; ok {
				if file, ok = m[k.key]; !ok {
					return nil, errors.Newf("%s/%s: keygen makes no value for it", s.name, k.key)
				}
			}
			b, err := os.ReadFile(filepath.Join(dir, file))
			if err != nil {
				return nil, errors.Wrapf(err, "%s/%s", s.name, k.key)
			}
			values[k.remote] = string(b)
		}
	}
	return values, nil
}

// generateFor returns new values for one Secret, by its keys.
func generateFor(s secret) (map[string]string, error) {
	byRemote, err := generate([]secret{s})
	if err != nil {
		return nil, err
	}
	values := make(map[string]string, len(s.keys))
	for _, k := range s.keys {
		values[k.key] = byRemote[k.remote]
	}
	return values, nil
}

// password is 40 hexadecimal characters (160 bits): letters and digits,
// which the admin password policy wants, and nothing to quote in SQL or a
// shell. Hex has both but by chance, so it draws again until it does.
func password() (string, error) {
	for {
		b := make([]byte, 20)
		if _, err := rand.Read(b); err != nil {
			return "", errors.WithStack(err)
		}
		pw := hex.EncodeToString(b)
		if hasLetterAndDigit(pw) {
			return pw, nil
		}
	}
}

func hasLetterAndDigit(s string) bool {
	letter, digit := false, false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'f':
			letter = true
		case r >= '0' && r <= '9':
			digit = true
		}
	}
	return letter && digit
}
