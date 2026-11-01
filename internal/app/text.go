package app

import "strings"

// blank reports whether s holds nothing but whitespace.
func blank(s string) bool { return strings.TrimSpace(s) == "" }
