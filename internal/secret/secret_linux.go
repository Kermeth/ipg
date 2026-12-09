//go:build linux

package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"sync"
)

// prefix marks a value sealed here.
const prefix = keyringPrefix

// keySize is the sealing key's length: AES-256.
const keySize = 32

// keyStore keeps the sealing key outside the database. load returns it, first making and
// storing one when there is none and create is set; with none and create unset it returns nil
// and no error. Its errors are keyringErrors naming why the keyring cannot be used.
type keyStore interface {
	load(create bool) ([]byte, error)
}

// keys is the desktop keyring (keyring_linux.go); tests put memoryKeys in its place.
var keys keyStore = secretService{attrs: sealAttrs, label: sealLabel}

// master is the sealing key once read or made, and why the keyring cannot be used once that is
// known. Both last for the process: a keyring that failed is not asked again until the next
// start, so a dismissed unlock prompt does not come back at every read of the key.
var master struct {
	mu     sync.Mutex
	key    []byte
	reason string
}

// errNoKey: the keyring works but holds no sealing key, so nothing sealed with one opens.
var errNoKey = errors.New("the keyring holds no sealing key")

// masterKey returns the sealing key, making one when create is set and the keyring has none.
func masterKey(create bool) ([]byte, error) {
	master.mu.Lock()
	defer master.mu.Unlock()
	if master.key != nil {
		return master.key, nil
	}
	if master.reason != "" {
		return nil, keyringError{reason: master.reason}
	}
	key, err := keys.load(create)
	if err != nil {
		master.reason = reasonOf(err)
		return nil, err
	}
	if len(key) != keySize {
		// No key yet: not remembered, so the next Seal makes one.
		return nil, errNoKey
	}
	master.key = key
	return key, nil
}

// Supported says the keyring can seal: it holds the sealing key, or has just stored a new one.
// The first call may show the keyring's unlock prompt and wait for it.
func Supported() bool {
	_, err := masterKey(true)
	return err == nil
}

// Unavailable says why sealing does not work here, once a call has found out (one of the
// Reason constants); "" while it works or before anything has asked.
func Unavailable() string {
	master.mu.Lock()
	defer master.mu.Unlock()
	return master.reason
}

// protect encrypts with AES-256-GCM under the sealing key: a fresh nonce, then the ciphertext,
// with entropy as additional data.
func protect(plain []byte) ([]byte, error) {
	key, err := masterKey(true)
	if err != nil {
		return nil, err
	}
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, plain, entropy), nil
}

// unprotect opens what protect sealed. It never makes a sealing key: a new one opens nothing.
func unprotect(sealed []byte) ([]byte, error) {
	key, err := masterKey(false)
	if err != nil {
		return nil, err
	}
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	n := aead.NonceSize()
	if len(sealed) < n+aead.Overhead() {
		return nil, ErrUnreadable
	}
	return aead.Open(nil, sealed[:n], sealed[n:], entropy)
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// keyringError is why the keyring cannot be used: one of the Reason constants, and the cause.
type keyringError struct {
	reason string
	err    error
}

func (e keyringError) Error() string {
	if e.err == nil {
		return "keyring unavailable: " + e.reason
	}
	return "keyring unavailable: " + e.reason + ": " + e.err.Error()
}

func (e keyringError) Unwrap() error { return e.err }

func reasonOf(err error) string {
	var ke keyringError
	if errors.As(err, &ke) && ke.reason != "" {
		return ke.reason
	}
	return ReasonFailed
}

// memoryKeys keeps the sealing key in memory: the keyring of tests.
type memoryKeys struct {
	mu  sync.Mutex
	key []byte
}

func (m *memoryKeys) load(create bool) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.key == nil && create {
		m.key = make([]byte, keySize)
		if _, err := rand.Read(m.key); err != nil {
			return nil, err
		}
	}
	return m.key, nil
}

// UseMemoryKeyring keeps the sealing key in memory instead of the desktop keyring, for the rest
// of the process. Tests call it (internal/app's TestMain), so that `go test` never reads or
// writes the user's keyring.
func UseMemoryKeyring() { useKeys(&memoryKeys{}) }

// useKeys puts ks in the keyring's place and forgets what the last one gave.
func useKeys(ks keyStore) {
	master.mu.Lock()
	defer master.mu.Unlock()
	keys = ks
	master.key, master.reason = nil, ""
}
