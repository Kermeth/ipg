// Package secret seals values the app must keep but nobody else should read: the API keys of
// hosted servers. On Windows a sealed value is encrypted with DPAPI for the signed-in Windows
// account, so the database file alone (a copy, a backup, a bug report) does not give the key
// away; it opens only for that account on that machine.
//
// A stored value carries its scheme as a prefix. A value with no known prefix is plain text
// from before sealing, and Open returns it as it is, so callers can read it and seal it again.
// Pure apart from the OS call behind protect/unprotect.
package secret

import (
	"encoding/base64"
	"errors"
	"strings"
)

// prefix marks a DPAPI-sealed value.
const prefix = "dpapi:v1:"

// entropy binds the seal to this app: another program running as the same user cannot open
// the value with a bare CryptUnprotectData. Never change it, or every stored key is lost.
var entropy = []byte("ipg api key")

// ErrUnreadable is a sealed value that does not open here: the database came from another
// account or machine, or the bytes are damaged. The key has to be entered again.
var ErrUnreadable = errors.New("sealed value cannot be opened on this account")

// Seal returns plain sealed for storage. Empty stays empty (no key is not a secret).
// Where the OS offers no sealing (Supported is false), the value is returned as it is.
func Seal(plain string) (string, error) {
	if plain == "" || !Supported {
		return plain, nil
	}
	out, err := protect([]byte(plain))
	if err != nil {
		return "", err
	}
	return prefix + base64.StdEncoding.EncodeToString(out), nil
}

// Open returns the plain value of a stored one: a sealed value is opened, anything else is
// plain text kept from before sealing and comes back unchanged.
func Open(stored string) (string, error) {
	if !IsSealed(stored) {
		return stored, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, prefix))
	if err != nil {
		return "", ErrUnreadable
	}
	out, err := unprotect(raw)
	if err != nil {
		return "", ErrUnreadable
	}
	return string(out), nil
}

// IsSealed says the stored value is sealed rather than plain.
func IsSealed(stored string) bool { return strings.HasPrefix(stored, prefix) }

// NeedsSealing says a stored value is plain text that this OS could seal.
func NeedsSealing(stored string) bool { return stored != "" && Supported && !IsSealed(stored) }
