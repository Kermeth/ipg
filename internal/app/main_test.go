package app

import (
	"os"
	"testing"

	"ipg/internal/secret"
)

// Saved keys are sealed with a key kept in memory, never in the user's desktop keyring: tests
// must not read or write it (on Windows DPAPI needs no stand-in).
func TestMain(m *testing.M) {
	secret.UseMemoryKeyring()
	os.Exit(m.Run())
}
