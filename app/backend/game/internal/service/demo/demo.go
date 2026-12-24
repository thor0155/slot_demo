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

// keyPrefix + the demo session's ID: its wallet; + ":req:" + a req_id: the
// answer to that spin, for retries.
const keyPrefix = infra.RedisPrefix + "demo:"

// Wallet is a demo session's virtual money and feature state.
type Wallet struct {
	Balance int64      `json:"balance"`
	State   slot.State `json:"state"`
	Spins   uint64     `json:"spins"` // spins played, which numbers the rounds
}

type Store struct{ rdb db.RedisDB }

func ProvideStore(rdb db.RedisDB) *Store { return &Store{rdb: rdb} }

func walletKey(id string) string        { return keyPrefix + id }
func answerKey(id, reqID string) string { return keyPrefix + id + ":req:" + reqID }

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

// Save stores the wallet, keeping its expiry; a wallet that is gone stays gone.
func (s *Store) Save(ctx context.Context, id string, w *Wallet) error {
	b, err := json.Marshal(w)
	if err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(s.rdb.Client().SetArgs(ctx, walletKey(id), b, redis.SetArgs{Mode: "XX", KeepTTL: true}).Err())
}

// Answer returns the answer stored for the spin reqID, or nil.
func (s *Store) Answer(ctx context.Context, id, reqID string) ([]byte, error) {
	b, err := s.rdb.Client().Get(ctx, answerKey(id, reqID)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	return b, errors.WithStack(err)
}

// SaveSpin stores the wallet after a spin and the spin's answer together.
// The answer lives as long as the wallet, so a retry gets it again.
func (s *Store) SaveSpin(ctx context.Context, id string, w *Wallet, reqID string, answer []byte) error {
	b, err := json.Marshal(w)
	if err != nil {
		return errors.WithStack(err)
	}
	c := s.rdb.Client()
	ttl, err := c.PTTL(ctx, walletKey(id)).Result()
	if err != nil {
		return errors.WithStack(err)
	}
	if ttl <= 0 {
		return ErrGone
	}
	_, err = c.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.SetArgs(ctx, walletKey(id), b, redis.SetArgs{Mode: "XX", KeepTTL: true})
		p.Set(ctx, answerKey(id, reqID), answer, ttl)
		return nil
	})
	return errors.WithStack(err)
}

// ErrGone: the demo wallet expired with its session.
var ErrGone = errors.New("demo wallet gone")
