package secret

import (
	"os"
	"strings"
	"testing"
)

// Tests never reach the desktop keyring: on Linux the sealing key lives in memory (the live
// keyring test in secret_linux_test.go opts in with IPG_KEYRING_LIVE).
func TestMain(m *testing.M) {
	UseMemoryKeyring()
	os.Exit(m.Run())
}

func TestRoundTrip(t *testing.T) {
	const key = "sk-or-v1-0123456789abcdef"
	sealed, err := Seal(key)
	if err != nil {
		t.Fatal(err)
	}
	if Supported() {
		if !IsSealed(sealed) || strings.Contains(sealed, key) {
			t.Fatalf("not sealed: %q", sealed)
		}
	}
	got, err := Open(sealed)
	if err != nil || got != key {
		t.Fatalf("Open = %q, %v", got, err)
	}
}

func TestEmptyStaysEmpty(t *testing.T) {
	if s, err := Seal(""); s != "" || err != nil {
		t.Fatalf("Seal(\"\") = %q, %v", s, err)
	}
	if NeedsSealing("") {
		t.Fatal("empty needs no sealing")
	}
}

// A key stored before sealing reads as it is, and is marked for sealing.
func TestPlainPassesThrough(t *testing.T) {
	got, err := Open("sk-plain")
	if err != nil || got != "sk-plain" {
		t.Fatalf("Open = %q, %v", got, err)
	}
	if NeedsSealing("sk-plain") != Supported() {
		t.Fatal("plain value should need sealing where sealing exists")
	}
}

func TestDamagedIsUnreadable(t *testing.T) {
	if !Supported() {
		t.Skip("no sealing here")
	}
	for _, v := range []string{prefix + "!!!", prefix + "AAAA"} {
		if _, err := Open(v); err != ErrUnreadable {
			t.Fatalf("Open(%q): %v", v, err)
		}
	}
}

// A value sealed on another OS (a database copied between Windows and Linux) never opens: the
// key has to be entered again, as for another account's.
func TestOtherSchemeIsUnreadable(t *testing.T) {
	for _, v := range []string{dpapiPrefix + "AAAA", keyringPrefix + "AAAA"} {
		if prefix != "" && strings.HasPrefix(v, prefix) {
			continue
		}
		if _, err := Open(v); err != ErrUnreadable {
			t.Fatalf("Open(%q): %v", v, err)
		}
		if NeedsSealing(v) {
			t.Fatalf("%q is sealed, not plain", v)
		}
	}
}

// Another program's seal (no entropy, or another one) does not open as ours.
func TestOtherEntropyIsUnreadable(t *testing.T) {
	if !Supported() {
		t.Skip("no sealing here")
	}
	saved := entropy
	entropy = []byte("someone else")
	sealed, err := Seal("k")
	entropy = saved
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(sealed); err != ErrUnreadable {
		t.Fatalf("opened with the wrong entropy: %v", err)
	}
}

func TestScheme(t *testing.T) {
	for stored, want := range map[string]string{
		"":                    "",
		"sk-plain":            SchemePlain,
		dpapiPrefix + "AAAA":  SchemeDPAPI,
		keyringPrefix + "AAA": SchemeKeyring,
	} {
		if got := Scheme(stored); got != want {
			t.Errorf("Scheme(%q) = %q, want %q", stored, got, want)
		}
	}
	if !Supported() {
		return
	}
	sealed, err := Seal("k")
	if err != nil {
		t.Fatal(err)
	}
	if got := Scheme(sealed); got == SchemePlain || got == "" {
		t.Fatalf("a sealed value reads as %q", got)
	}
}
