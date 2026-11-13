package main

import (
	"embed"
	"log"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/app"
	"ipg/internal/store"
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

func main() {
	dbPath, err := store.DefaultPath()
	if err != nil {
		log.Fatalf("resolving database path: %v", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("opening database: %v", err)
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
		Services: []application.Service{
			application.NewService(settings),
			application.NewService(themes),
			application.NewService(worlds),
			application.NewService(characters),
			application.NewService(portraits),
			application.NewService(images),
			application.NewService(presets),
			application.NewService(chat),
			application.NewService(maps),
			application.NewService(memories),
			application.NewService(lorebooks),
			application.NewService(arcs),
			application.NewService(mapImports),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	wails.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "ipg",
		Width:  1100,
		Height: 720,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 50,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(6, 7, 15),
		URL:              "/",
	})

	if err := wails.Run(); err != nil {
		log.Fatal(err)
	}
}
