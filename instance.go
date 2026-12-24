package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// restartEnv carries the process a restarted app takes over from.
const restartEnv = "IPG_RESTART_PID"

// mainWindow is the window a second launch brings forward, once there is one.
var mainWindow atomic.Pointer[application.WebviewWindow]

// singleInstance keeps one app per database: two would write to it at once, and each would
// think its own view of the story was current. A second launch shows the first one's window
// and ends. Another data folder is another app.
func singleInstance(dbPath string) *application.SingleInstanceOptions {
	// Wails takes the lock over D-Bus on Linux and refuses to start without it, which is worse
	// than two windows.
	if runtime.GOOS == "linux" {
		conn, err := dbus.ConnectSessionBus()
		if err != nil {
			return nil
		}
		conn.Close()
	}
	if runtime.GOOS == "windows" {
		dbPath = strings.ToLower(dbPath)
	}
	sum := sha256.Sum256([]byte(dbPath))
	return &application.SingleInstanceOptions{
		UniqueID: "ipg-" + hex.EncodeToString(sum[:8]),
		OnSecondInstanceLaunch: func(application.SecondInstanceData) {
			w := mainWindow.Load()
			if w == nil {
				return
			}
			if w.IsMinimised() {
				w.UnMinimise()
			}
			w.Show()
			w.Focus()
		},
	}
}

// startAgain launches the app anew; the new process waits for this one to end.
func startAgain() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Env = append(os.Environ(), restartEnv+"="+strconv.Itoa(os.Getpid()))
	return cmd.Start()
}

// awaitPredecessor waits, ten seconds at most, for the process that started this one again,
// which still holds the instance lock and the database.
func awaitPredecessor() {
	pid, err := strconv.Atoi(os.Getenv(restartEnv))
	os.Unsetenv(restartEnv)
	if err != nil || pid <= 0 {
		return
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, err := p.Wait(); err == nil {
			return
		}
		// Unix waits only for children, but can ask whether a process is there.
		for runtime.GOOS != "windows" && p.Signal(syscall.Signal(0)) == nil {
			time.Sleep(50 * time.Millisecond)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
}
