package slot

import (
	"crypto/rand"
	"encoding/binary"
)

// RNG returns a uniform integer in [0, n). n > 0.
type RNG interface {
	IntN(n int) int
}

// CryptoRNG draws from crypto/rand. Production spins use it.
type CryptoRNG struct{}

// IntN uses rejection sampling, so every value is equally likely.
func (CryptoRNG) IntN(n int) int {
	if n <= 0 {
		panic("slot: IntN with n <= 0")
	}
	max := ^uint64(0) - (^uint64(0) % uint64(n)) // largest multiple of n
	var b [8]byte
	for {
		if _, err := rand.Read(b[:]); err != nil {
			panic(err) // crypto/rand.Read never fails on supported platforms
		}
		if v := binary.LittleEndian.Uint64(b[:]); v < max {
			return int(v % uint64(n))
		}
	}
}

func pick[T any](rng RNG, table []Weighted[T], total int) T {
	r := rng.IntN(total)
	for _, w := range table {
		if r < w.Weight {
			return w.Value
		}
		r -= w.Weight
	}
	return table[len(table)-1].Value
}

func totalWeight[T any](table []Weighted[T]) int {
	t := 0
	for _, w := range table {
		t += w.Weight
	}
	return t
}
