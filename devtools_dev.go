//go:build !production

package main

import (
	"os"
	"strconv"
)

// devtoolsArgs opens WebView2's DevTools port when IPG_DEVTOOLS_PORT is set, so Playwright
// can attach to the running app (chromium.connectOverCDP). Wails creates WebView2 with its
// own loader, which ignores WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS, so the app must ask.
// Debug builds only: anything on this machine that reaches the port can drive the app.
func devtoolsArgs() []string {
	port, err := strconv.Atoi(os.Getenv("IPG_DEVTOOLS_PORT"))
	if err != nil || port <= 0 || port > 65535 {
		return nil
	}
	return []string{"--remote-debugging-port=" + strconv.Itoa(port)}
}
