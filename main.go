package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/app"
	"ipg/internal/buildinfo"
	"ipg/internal/store"
	"ipg/internal/trace"
)

//go:embed all:frontend/dist
var assets embed.FS

func init() {
	// Registering events gives the binding generator their payload types.
	application.RegisterEvent[app.ChatState](app.EventChatState)
	application.RegisterEvent[app.ChatStream](app.EventChatStream)
	application.RegisterEvent[app.TrackersUpdated](app.EventTrackers)
	application.RegisterEvent[app.MemoryUpdated](app.EventMemory)
	application.RegisterEvent[app.MapUpdated](app.EventMap)
	application.RegisterEvent[app.SceneStarted](app.EventScene)
	application.RegisterEvent[app.DiceRolled](app.EventDice)
	application.RegisterEvent[app.ActivityUpdated](app.EventActivity)
	application.RegisterEvent[app.EmbedProgress](app.EventEmbedProgress)
	application.RegisterEvent[app.InterviewStream](app.EventInterview)
	application.RegisterEvent[app.RecurringPerson](app.EventRecurring)
}

// fatal traces why the app cannot start (the code only: the text names the user's folders),
// then exits as log.Fatal does.
func fatal(stage string, err error) {
	trace.Warn(trace.OpFatal, trace.OneOf("stage", stage, "path", "store", "run"), trace.Code(err))
	trace.FlushGlobal()
	log.Fatalf("%s: %v", stage, err)
}

func main() {
	started := time.Now()
	dbPath, err := store.DefaultPath()
	if err != nil {
		log.Fatalf("resolving database path: %v", err)
	}
	// The trace log opens first, so the migrations and anything that fails at startup are in it.
	// It holds nothing of the story, so release builds keep it too.
	if sink, err := trace.Open(filepath.Join(filepath.Dir(dbPath), "logs")); err == nil {
		trace.SetGlobal(sink)
		defer sink.Close()
	}
	defer func() {
		if v := recover(); v != nil {
			app.Panicked(v, debug.Stack())
			panic(v)
		}
	}()
	trace.Event(trace.OpStart, trace.Env("version", buildinfo.String()),
		trace.Env("go", runtime.Version()), trace.Env("os", runtime.GOOS), trace.Env("arch", runtime.GOARCH),
		trace.N("pid", os.Getpid()))
	defer func() { trace.Event(trace.OpStop, trace.Ms("uptime", time.Since(started))) }()

	st, err := store.Open(dbPath)
	if err != nil {
		fatal("store", err)
	}
	// main owns the store for the process lifetime; services borrow it.
	defer st.Close()

	// Settings starts first: it owns the model client the services added later borrow.
	settings := app.NewSettingsService(st)
	// Kept model answers for the replay bench, beside the DB: debug builds only, and off until
	// the user turns it on. A release build has no folder, so it keeps nothing.
	app.SetCaptureDir(settings, filepath.Join(filepath.Dir(dbPath), "captures"))
	themes := app.NewThemeService(st)
	worlds := app.NewWorldService(st)
	characters := app.NewCharacterService(st)
	portraits := app.NewPortraitService(st)
	images := app.NewImageService(st)
	presets := app.NewPresetService(st)
	// One queue for every model call in the app: the server generates one reply at a time.
	queue := app.NewModelQueue()
	chat := app.NewChatService(st, settings, queue)
	maps := app.NewMapService(st, queue)
	memories := app.NewMemoryService(chat)
	lorebooks := app.NewLoreService(chat)
	arcs := app.NewArcService(chat)
	mapImports := app.NewMapImportService(chat)

	wails := application.New(application.Options{
		Name:        "ipg",
		Description: "Memory-first roleplay on a local model",
		// Every error a bound method returns is traced by service and code, never its text.
		Services: []application.Service{
			app.TracedService("settings", settings),
			app.TracedService("theme", themes),
			app.TracedService("world", worlds),
			app.TracedService("character", characters),
			app.TracedService("portrait", portraits),
			app.TracedService("image", images),
			app.TracedService("preset", presets),
			app.TracedService("chat", chat),
			app.TracedService("map", maps),
			app.TracedService("memory", memories),
			app.TracedService("lore", lorebooks),
			app.TracedService("arc", arcs),
			app.TracedService("mapimport", mapImports),
		},
		// Wails' own logger stays on stderr, never in the trace file: at Debug it writes every
		// bound call's arguments and result, which is the whole story.
		ErrorHandler: app.TraceWailsError,
		PanicHandler: app.TracePanic,
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		Windows: application.WindowsOptions{
			AdditionalBrowserArgs: devtoolsArgs(),
		},
	})

	ws, saved := loadWindowState(st)
	window := wails.Window.NewWithOptions(windowOptions(application.WebviewWindowOptions{
		Title: "ipg",
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 50,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(6, 7, 15),
		URL:              "/",
	}, ws))
	keepWindowState(st, window, ws, saved)

	if err := wails.Run(); err != nil {
		fatal("run", err)
	}
}
