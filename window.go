package main

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"ipg/internal/store"
)

// The main window opens large, never shrinks past what the chat can lay out, and comes back
// at the size and maximised state it was closed in. It always opens centred: a remembered
// position can sit on a monitor that is no longer there.
const (
	defaultWidth  = 1440
	defaultHeight = 900
	minWidth      = 1000
	minHeight     = 640
	// windowKey is the settings key holding windowState as JSON.
	windowKey = "window.state"
)

// windowState is what is kept between runs, in DIPs (as Wails sizes windows).
type windowState struct {
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised"`
}

// loadWindowState reads the last run's window, or the default when there is none or it is
// unreadable. The size never goes under the minimum.
func loadWindowState(st *store.Store) (windowState, bool) {
	def := windowState{Width: defaultWidth, Height: defaultHeight}
	raw, err := st.Setting(context.Background(), windowKey, "")
	if err != nil || raw == "" {
		return def, false
	}
	var ws windowState
	if json.Unmarshal([]byte(raw), &ws) != nil || ws.Width <= 0 || ws.Height <= 0 {
		return def, false
	}
	ws.Width = max(ws.Width, minWidth)
	ws.Height = max(ws.Height, minHeight)
	return ws, true
}

// windowOptions applies a state to the window's options.
func windowOptions(o application.WebviewWindowOptions, ws windowState) application.WebviewWindowOptions {
	o.Width, o.Height = ws.Width, ws.Height
	o.MinWidth, o.MinHeight = minWidth, minHeight
	if ws.Maximised {
		o.StartState = application.WindowStateMaximised
	}
	return o
}

// keepWindowState follows the window's normal (not maximised) size while it runs and saves it
// with the maximised state when the window closes. On the first run, with nothing saved, a
// default bigger than the screen's work area is brought inside it.
func keepWindowState(st *store.Store, w *application.WebviewWindow, ws windowState, saved bool) {
	var mu sync.Mutex
	normal := ws
	w.OnWindowEvent(events.Common.WindowDidResize, func(*application.WindowEvent) {
		if w.IsMaximised() || w.IsMinimised() {
			return
		}
		width, height := w.Size()
		if width <= 0 || height <= 0 {
			return
		}
		mu.Lock()
		normal.Width, normal.Height = width, height
		mu.Unlock()
	})
	if !saved {
		var once sync.Once
		w.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
			once.Do(func() { fitScreen(w) })
		})
	}
	w.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
		mu.Lock()
		out := normal
		mu.Unlock()
		out.Maximised = w.IsMaximised()
		if raw, err := json.Marshal(out); err == nil {
			// Not kept is no worse than the default next time.
			_ = st.SetSetting(context.Background(), windowKey, string(raw))
		}
	})
}

// fitScreen shrinks the window to 90% of its screen's work area when the default does not fit
// (a laptop at 150% has about 1280×680 to give), and maximises it when even that is under the
// minimum.
func fitScreen(w *application.WebviewWindow) {
	screen, err := w.GetScreen()
	if err != nil || screen == nil {
		return
	}
	area := screen.WorkArea
	width, height := w.Size()
	if width <= area.Width && height <= area.Height {
		return
	}
	fit := func(want, room int) int { return min(want, room*9/10) }
	nw, nh := fit(width, area.Width), fit(height, area.Height)
	if nw < minWidth || nh < minHeight {
		w.Maximise()
		return
	}
	w.SetSize(nw, nh)
	w.Center()
}
