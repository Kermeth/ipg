//go:build production

package main

// devtoolsArgs is nil in release builds: they never open a DevTools port.
func devtoolsArgs() []string { return nil }
