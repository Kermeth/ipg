//go:build linux

package secret

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/godbus/dbus/v5"
)

// countingKeys is a keyring that counts how often it is asked, and fails when told to.
type countingKeys struct {
	memoryKeys
	calls int
	fail  error
}

func (c *countingKeys) load(create bool) ([]byte, error) {
	c.calls++
	if c.fail != nil {
		return nil, c.fail
	}
	return c.memoryKeys.load(create)
}

func withKeys(t *testing.T, ks keyStore) {
	t.Helper()
	useKeys(ks)
	t.Cleanup(func() { useKeys(&memoryKeys{}) })
}

// With no keyring, a key stays plain text and still works, Unavailable says why, and the
// keyring is asked once a run, not at every key read.
func TestNoKeyringStaysPlain(t *testing.T) {
	ks := &countingKeys{fail: keyringError{ReasonNoKeyring, errors.New("no owner")}}
	withKeys(t, ks)
	sealed, err := Seal("sk-x")
	if err != nil || sealed != "sk-x" {
		t.Fatalf("Seal = %q, %v", sealed, err)
	}
	if NeedsSealing("sk-x") || Supported() {
		t.Fatal("nothing can seal without a keyring")
	}
	if got, err := Open("sk-x"); err != nil || got != "sk-x" {
		t.Fatalf("Open = %q, %v", got, err)
	}
	if _, err := Open(keyringPrefix + "AAAA"); err != ErrUnreadable {
		t.Fatalf("a sealed value opened with no keyring: %v", err)
	}
	if got := Unavailable(); got != ReasonNoKeyring {
		t.Fatalf("Unavailable = %q", got)
	}
	if ks.calls != 1 {
		t.Fatalf("keyring asked %d times", ks.calls)
	}
}

// A dismissed prompt and anything unexpected are told apart for the trace log.
func TestReasons(t *testing.T) {
	for err, want := range map[error]string{
		keyringError{ReasonDismissed, nil}: ReasonDismissed,
		errors.New("odd"):                  ReasonFailed,
	} {
		withKeys(t, &countingKeys{fail: err})
		if Supported() {
			t.Fatal("supported with a failing keyring")
		}
		if got := Unavailable(); got != want {
			t.Errorf("%v: Unavailable = %q, want %q", err, got, want)
		}
	}
}

// Nothing reaches the keyring until there is a key to seal or a sealed one to open: a local
// setup with no key never touches it.
func TestKeyringOnlyForKeys(t *testing.T) {
	ks := &countingKeys{}
	withKeys(t, ks)
	_, _ = Seal("")
	_ = NeedsSealing("")
	_, _ = Open("")
	_, _ = Open("sk-plain")
	_ = Scheme(keyringPrefix + "AAAA")
	if ks.calls != 0 || Unavailable() != "" {
		t.Fatalf("keyring asked %d times", ks.calls)
	}
}

// Opening never makes a sealing key: a keyring that lost it (reset, another machine) leaves the
// stored key unreadable, to be entered again, and makes no key nobody asked for.
func TestNewKeyringOpensNothing(t *testing.T) {
	sealed, err := Seal("sk-x")
	if err != nil {
		t.Fatal(err)
	}
	fresh := &countingKeys{}
	withKeys(t, fresh)
	if _, err := Open(sealed); err != ErrUnreadable {
		t.Fatalf("opened under another key: %v", err)
	}
	if fresh.key != nil {
		t.Fatal("Open made a sealing key")
	}
	// The next Seal still makes one: an empty keyring is not a broken one.
	if again, err := Seal("sk-x"); err != nil || !IsSealed(again) {
		t.Fatalf("Seal after an empty keyring = %q, %v", again, err)
	}
}

// Every seal of the same key differs (a fresh nonce), so equal keys do not show as equal.
func TestNonceIsFresh(t *testing.T) {
	a, _ := Seal("sk-x")
	b, _ := Seal("sk-x")
	if a == b {
		t.Fatal("two seals are identical")
	}
}

// The real keyring, under its own test item, removed afterwards. Opt in with
// IPG_KEYRING_LIVE=1 on a desktop session with a Secret Service running.
func TestLiveKeyring(t *testing.T) {
	if os.Getenv("IPG_KEYRING_LIVE") == "" {
		t.Skip("set IPG_KEYRING_LIVE=1 to use the desktop keyring")
	}
	ss := secretService{attrs: map[string]string{"application": "ipg", "purpose": "api-key-seal-test"},
		label: "ipg: test item, safe to delete"}
	removeItems(t, ss.attrs)
	t.Cleanup(func() { removeItems(t, ss.attrs) })

	if key, err := ss.load(false); err != nil || key != nil {
		t.Fatalf("load before any key = %v, %v", key, err)
	}
	made, err := ss.load(true)
	if err != nil || len(made) != keySize {
		t.Fatalf("make = %d bytes, %v", len(made), err)
	}
	read, err := ss.load(false)
	if err != nil || !bytes.Equal(read, made) {
		t.Fatalf("read back = %v, %v", read != nil, err)
	}

	// And through Seal and Open, as the app uses it.
	withKeys(t, ss)
	sealed, err := Seal("sk-live")
	if err != nil || !IsSealed(sealed) {
		t.Fatalf("Seal = %q, %v (%s)", sealed, err, Unavailable())
	}
	useKeys(ss) // a new run: the key is read from the keyring again
	if got, err := Open(sealed); err != nil || got != "sk-live" {
		t.Fatalf("Open = %q, %v", got, err)
	}
}

// removeItems deletes the keyring items with these attributes.
func removeItems(t *testing.T, attrs map[string]string) {
	t.Helper()
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	k := ssConn{conn}
	var unlocked, locked []dbus.ObjectPath
	if err := k.call(ssPath, ssService+".SearchItems", attrs).Store(&unlocked, &locked); err != nil {
		t.Fatal(err)
	}
	for _, item := range append(unlocked, locked...) {
		var prompt dbus.ObjectPath
		if err := k.call(item, ssItem+".Delete").Store(&prompt); err != nil {
			t.Fatal(err)
		}
		if err := k.prompt(prompt); err != nil {
			t.Fatal(err)
		}
	}
}
