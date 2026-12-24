// Package demo keeps the wallets of demo play (docs/02-game-service.md#demo-play):
// a platform demo launch has no player, so game plays it with virtual credits
// of its own. A demo wallet (balance and free spins state) lives in Redis
// for its session's lifetime and nowhere else: a demo spin calls no platform
// API, writes no round and no event, so it reaches no balance, ledger or report.
package demo

import (
	"context"
	"encoding/json"
	"time"

	"slotdemo/game/internal/service/infra"
	"slotdemo/game/internal/slot"

	"github.com/cockroachdb/errors"
	"github.com/redis/go-redis/v9"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/security"
)

// keyPrefix + the demo session's ID: its wallet.
const keyPrefix = infra.RedisPrefix + "demo:"

// Wallet is a demo session's virtual money and feature state, with the
// answer to its last spin. Only the last is kept: a session plays one spin
// at a time, so a retry can only be of the last one, and an anonymous player
// spinning on refilled credits leaves no trail of answers in Redis.
type Wallet struct {
	Balance    int64           `json:"balance"`
	State      slot.State      `json:"state"`
	Spins      uint64          `json:"spins"` // spins played, which numbers the rounds
	LastReqID  string          `json:"last_req_id,omitempty"`
	LastAnswer json.RawMessage `json:"last_answer,omitempty"`
}

type Store struct{ rdb db.RedisDB }

func ProvideStore(rdb db.RedisDB) *Store { return &Store{rdb: rdb} }

func walletKey(id string) string { return keyPrefix + id }

// Create opens a demo wallet with balance, kept for ttl, and returns its ID.
func (s *Store) Create(ctx context.Context, balance int64, ttl time.Duration) (string, error) {
	id, err := security.RandomToken(18) // 24 characters of [A-Za-z0-9_-]
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(Wallet{Balance: balance})
	if err != nil {
		return "", errors.WithStack(err)
	}
	if err := s.rdb.Client().Set(ctx, walletKey(id), b, ttl).Err(); err != nil {
		return "", errors.WithStack(err)
	}
	return id, nil
}

// Get returns the wallet, or nil once it is gone (expired with its session).
func (s *Store) Get(ctx context.Context, id string) (*Wallet, error) {
	raw, err := s.rdb.Client().Get(ctx, walletKey(id)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	var w Wallet
	if err := json.Unmarshal(raw, &w); err != nil {
		return nil, errors.WithStack(err)
	}
	return &w, nil
}

// Exists reports whether the wallet is still there.
func (s *Store) Exists(ctx context.Context, id string) (bool, error) {
	n, err := s.rdb.Client().Exists(ctx, walletKey(id)).Result()
	return n == 1, errors.WithStack(err)
}

// Save stores the wallet, keeping its expiry; a wallet that is gone stays
// gone (ErrGone).
func (s *Store) Save(ctx context.Context, id string, w *Wallet) error {
	b, err := json.Marshal(w)
	if err != nil {
		return errors.WithStack(err)
	}
	err = s.rdb.Client().SetArgs(ctx, walletKey(id), b, redis.SetArgs{Mode: "XX", KeepTTL: true}).Err()
	if errors.Is(err, redis.Nil) {
		return ErrGone
	}
	if err != nil {
		return errors.WithStack(err)
	}
	return nil
}

// Answer returns the answer to the spin reqID if it was the wallet's last,
// or nil.
func (s *Store) Answer(ctx context.Context, id, reqID string) ([]byte, error) {
	w, err := s.Get(ctx, id)
	if err != nil || w == nil || w.LastReqID != reqID {
		return nil, err
	}
	return w.LastAnswer, nil
}

// SaveSpin stores the wallet after a spin with the spin's answer, which
// replaces the last one.
func (s *Store) SaveSpin(ctx context.Context, id string, w *Wallet, reqID string, answer []byte) error {
	w.LastReqID, w.LastAnswer = reqID, answer
	return s.Save(ctx, id, w)
}

// ErrGone: the demo wallet expired with its session.
var ErrGone = errors.New("demo wallet gone")
