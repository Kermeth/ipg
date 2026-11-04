package store

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
)

// ID prefixes keep ids self-describing in logs and prompts.
const (
	prefixWorld      = "wld"
	prefixCharacter  = "chr"
	prefixScene      = "scn"
	prefixMessage    = "msg"
	prefixPreset     = "pst"
	prefixLocation   = "loc"
	prefixTracker    = "trk"
	prefixWindow     = "win"
	prefixEvent      = "evt"
	prefixSuggestion = "sug"
	prefixLorebook   = "lbk"
	prefixLoreEntry  = "lor"
	prefixThread     = "thr"
)

// newID returns a random, prefixed identifier such as "wld_9f2c1a7b40de".
func newID(prefix string) (string, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generating id: %w", err)
	}
	return prefix + "_" + hex.EncodeToString(b[:]), nil
}

// newSeed returns a random world seed. It must be unpredictable but is stored in the clear.
func newSeed() (uint64, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, fmt.Errorf("generating seed: %w", err)
	}
	return binary.LittleEndian.Uint64(b[:]), nil
}
