//go:build !windows && !linux

package secret

import "errors"

// prefix is empty: nothing is sealed here, and a value sealed elsewhere never opens.
const prefix = ""

// Supported is false: only Windows (DPAPI) and Linux (the desktop keyring) have a scheme.
// Values stay plain text in the settings table, and Settings says so.
func Supported() bool { return false }

// Unavailable says why sealing does not work here.
func Unavailable() string { return ReasonUnsupported }

// UseMemoryKeyring is for tests on Linux; there is nothing to stand in for here.
func UseMemoryKeyring() {}

var errUnsupported = errors.New("no sealing on this OS")

func protect([]byte) ([]byte, error)   { return nil, errUnsupported }
func unprotect([]byte) ([]byte, error) { return nil, errUnsupported }
