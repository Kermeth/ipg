//go:build !windows

package secret

import "errors"

// Supported is false: releases are Windows only, and other systems keep the key as plain
// text in the settings table until they get a keychain of their own.
const Supported = false

var errUnsupported = errors.New("no sealing on this OS")

func protect([]byte) ([]byte, error)   { return nil, errUnsupported }
func unprotect([]byte) ([]byte, error) { return nil, errUnsupported }
