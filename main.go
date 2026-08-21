package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/store"
)

//go:embed all:frontend/dist
var assets embed.FS

func init() {
	// Registering events gives the binding generator the payload type, so the JS side
	// gets a typed API. Narration streams token-by-token over narration.delta.
	application.RegisterEvent[string]("narration.delta")
	application.RegisterEvent[string]("turn.state")
	// The resolved roll, rendered as its arithmetic so the player can see why it went that way.
	application.RegisterEvent[string]("turn.roll")
	// Who is speaking this turn: an NPC's name, or empty for the Narrator.
	application.RegisterEvent[string]("turn.speaker")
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
	// main owns the store for the process lifetime; services borrow it. app.Run blocks
	// until exit, so this closes on the way out.
	defer st.Close()

	settings := NewSettingsService(st)
	campaigns := NewCampaignService(st)
	// CanonService borrows settings for the KoboldCpp client, so canon token counts use the
	// loaded model's own tokeniser. Settings must therefore start first.
	canon := NewCanonService(st, settings)
	cast := NewCastService(st)

	portraits := NewPortraitService(st)
	themes := NewThemeService(st)
	// One queue set, shared: a character reading and a player's turn are both model calls,
	// and the server does one thing at a time.
	queues := newModelQueues()
	characters := NewCharacterService(st, settings, queues)
	play := NewSessionService(st, settings, queues)

	app := application.New(application.Options{
		Name:        "ipg",
		Description: "An agentic TTRPG running entirely on a local model",
		Services: []application.Service{
			application.NewService(settings),
			application.NewService(campaigns),
			application.NewService(canon),
			application.NewService(cast),
			application.NewService(characters),
			application.NewService(portraits),
			application.NewService(themes),
			application.NewService(play),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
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

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
