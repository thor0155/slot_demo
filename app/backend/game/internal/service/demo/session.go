package demo

import (
	"context"
	"crypto/ed25519"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/service/infra"
	"slotdemo/pkg/platform"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/authx"
)

// TokenVersion is the version every demo session token carries: a demo
// session is revoked by its wallet going away, not by a version.
const TokenVersion = 1

// Issuer signs demo session tokens: game's session key, a demo audience of
// its own (so a demo token is never taken for a player's), and the demo
// wallet's ID as subject.
type Issuer struct{ *authx.Issuer }

func ProvideIssuer(cfg *config.Config, key infra.SessionKey) *Issuer {
	return &Issuer{authx.NewIssuer(ed25519.PrivateKey(key), cfg.SessionIssuer, platform.AudienceGameDemo, cfg.SessionTTL)}
}

// Verifier checks demo session tokens; one is valid while its wallet is there.
type Verifier struct{ *authx.Verifier }

func ProvideVerifier(cfg *config.Config, key infra.SessionKey, store *Store) *Verifier {
	pub := ed25519.PrivateKey(key).Public().(ed25519.PublicKey)
	return &Verifier{authx.NewVerifier(pub, cfg.SessionIssuer, platform.AudienceGameDemo, versions{store})}
}

// versions makes the demo wallets the token version store of demo tokens:
// a subject is at TokenVersion while its wallet exists.
type versions struct{ store *Store }

func (v versions) GetVersion(ctx context.Context, subject string) (uint32, bool, error) {
	ok, err := v.store.Exists(ctx, subject)
	if err != nil || !ok {
		return 0, false, err
	}
	return TokenVersion, true, nil
}

func (versions) SetVersion(context.Context, string, uint32) error {
	return errors.New("demo sessions have no token versions to set")
}
