package recovery

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew(t *testing.T) {
	codes, hashes, err := New(Count)
	require.NoError(t, err)
	require.Len(t, codes, Count)
	require.Len(t, hashes, Count)
	shape := regexp.MustCompile(`^[0-9a-hjkmnp-tv-z]{4}(-[0-9a-hjkmnp-tv-z]{4}){3}$`)
	seen := map[string]bool{}
	for i, c := range codes {
		assert.Regexp(t, shape, c)
		assert.False(t, seen[c], "duplicate %s", c)
		seen[c] = true
		normal, ok := Normalize(c)
		require.True(t, ok, c)
		assert.Equal(t, hashes[i], Hash(normal), "the stored hash is of the code shown")
	}
}

func TestNormalize(t *testing.T) {
	const want = "0123456789abcdef"
	for _, in := range []string{
		"0123-4567-89ab-cdef",
		"0123456789abcdef",
		"0123 4567 89AB CDEF",
		"O123-4567-89ab-cdef", // O for 0
		"0i23-4567-89ab-cdef", // I for 1
		"0L23-4567-89ab-cdef", // L for 1
	} {
		got, ok := Normalize(in)
		assert.True(t, ok, in)
		assert.Equal(t, want, got, in)
	}
	for _, in := range []string{
		"",
		"0123-4567-89ab-cde",    // too short
		"0123-4567-89ab-cdef0",  // too long
		"0123-4567-89ab-cdeu",   // u is not in the alphabet
		"0123-4567-89ab-cde!",   // nor is punctuation
		strings.Repeat("0", 32), // nor a long run
	} {
		_, ok := Normalize(in)
		assert.False(t, ok, in)
	}
}
