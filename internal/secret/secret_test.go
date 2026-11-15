package secret

import (
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	const key = "sk-or-v1-0123456789abcdef"
	sealed, err := Seal(key)
	if err != nil {
		t.Fatal(err)
	}
	if Supported {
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
	if NeedsSealing("sk-plain") != Supported {
		t.Fatal("plain value should need sealing where sealing exists")
	}
}

func TestDamagedIsUnreadable(t *testing.T) {
	if _, err := Open(prefix + "!!!"); err != ErrUnreadable {
		t.Fatalf("bad base64: %v", err)
	}
	if !Supported {
		return
	}
	if _, err := Open(prefix + "AAAA"); err != ErrUnreadable {
		t.Fatalf("bad blob: %v", err)
	}
}

// Another program's DPAPI blob (no entropy, or another one) does not open as ours.
func TestOtherEntropyIsUnreadable(t *testing.T) {
	if !Supported {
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
