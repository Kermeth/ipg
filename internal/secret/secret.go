// Package secret seals values the app must keep but nobody else should read: the API keys of
// hosted servers. A sealed value does not give the key away from the database file alone (a
// copy, a backup, a bug report):
//
//   - On Windows it is encrypted with DPAPI for the signed-in Windows account, so it opens only
//     for that account on that machine.
//   - On Linux it is encrypted with AES-256-GCM under a random key kept in the desktop's
//     keyring (the freedesktop Secret Service: GNOME Keyring, oo7, KWallet), as Chrome does
//     there. It opens only while that keyring holds the key and is unlocked.
//
// Where neither exists (no keyring running, its unlock prompt dismissed, another OS), values
// stay plain text, and Scheme lets the settings screen say so.
//
// A stored value carries its scheme as a prefix. A value with no known prefix is plain text,
// from before sealing or from a run with no keyring, and Open returns it as it is, so callers
// can read it and seal it again. Pure apart from the OS calls behind protect/unprotect.
package secret

import (
	"encoding/base64"
	"errors"
	"strings"
)

// The prefixes of sealed values, one per scheme. Never change them, or every stored key is
// read as plain text.
const (
	dpapiPrefix   = "dpapi:v1:"
	keyringPrefix = "keyring:v1:"
)

// Schemes, as Scheme names them for the settings screen.
const (
	SchemeDPAPI   = "dpapi"
	SchemeKeyring = "keyring"
	SchemePlain   = "plain"
)

// entropy binds the seal to this app: another program running as the same user cannot open
// the value with a bare CryptUnprotectData, and on Linux it is the cipher's additional data.
// Never change it, or every stored key is lost.
var entropy = []byte("ipg api key")

// ErrUnreadable is a sealed value that does not open here: the database came from another
// account, machine or OS, the keyring is locked or no longer holds the key, or the bytes are
// damaged. The key has to be entered again.
var ErrUnreadable = errors.New("sealed value cannot be opened on this account")

// Seal returns plain sealed for storage. Empty stays empty (no key is not a secret).
// Where the OS offers no sealing (Supported is false), the value is returned as it is.
func Seal(plain string) (string, error) {
	if plain == "" || !Supported() {
		return plain, nil
	}
	out, err := protect([]byte(plain))
	if err != nil {
		return "", err
	}
	return prefix + base64.StdEncoding.EncodeToString(out), nil
}

// Open returns the plain value of a stored one: a sealed value is opened, anything else is
// plain text and comes back unchanged. A value sealed by another OS's scheme never opens.
func Open(stored string) (string, error) {
	if !IsSealed(stored) {
		return stored, nil
	}
	if prefix == "" || !strings.HasPrefix(stored, prefix) {
		return "", ErrUnreadable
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

// IsSealed says the stored value is sealed (by any scheme) rather than plain.
func IsSealed(stored string) bool {
	return strings.HasPrefix(stored, dpapiPrefix) || strings.HasPrefix(stored, keyringPrefix)
}

// NeedsSealing says a stored value is plain text that this OS could seal. It asks Supported
// last: on Linux that reaches the keyring, which is only worth doing for a key to seal.
func NeedsSealing(stored string) bool { return stored != "" && !IsSealed(stored) && Supported() }

// Scheme says how a stored value is kept: SchemeDPAPI, SchemeKeyring, SchemePlain, or "" for
// no value. It reads the prefix only and never reaches the OS.
func Scheme(stored string) string {
	switch {
	case stored == "":
		return ""
	case strings.HasPrefix(stored, dpapiPrefix):
		return SchemeDPAPI
	case strings.HasPrefix(stored, keyringPrefix):
		return SchemeKeyring
	}
	return SchemePlain
}

// Why sealing is unavailable, as Unavailable reports it: a closed set, for the trace log.
const (
	ReasonUnsupported = "unsupported" // the OS has no scheme
	ReasonNoKeyring   = "no-keyring"  // no Secret Service on the session bus, or no lasting collection
	ReasonDismissed   = "dismissed"   // the user dismissed the keyring's unlock prompt
	ReasonTimeout     = "timeout"     // the keyring did not answer, or nobody answered its prompt
	ReasonFailed      = "failed"      // anything else (a damaged key in the keyring, a refused call)
)

// Reasons lists every reason, for a closed-set trace field.
var Reasons = []string{ReasonUnsupported, ReasonNoKeyring, ReasonDismissed, ReasonTimeout, ReasonFailed}
