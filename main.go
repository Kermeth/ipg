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
	// Both carry the campaign, because one queue set serves them all and a card being read in
	// another campaign must not put "Thinking…" on this play screen.
	application.RegisterEvent[TurnState]("turn.state")
	// Which part of the turn is running. The queue only knows "busy" and "streaming", which
	// described routing, a check, narration and a fifteen-second scene end identically.
	application.RegisterEvent[TurnStage]("turn.stage")
	// The resolved roll as a JSON rules.Detail, so the player can take the arithmetic apart:
	// every modifier with its source, whether a target's tag inverted, the net and the band.
	// Empty string means there is no roll to show — an ordinary turn, or a check that failed.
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
	// One queue set, shared: a character reading, a world reading and a player's turn are all
	// model calls, and the server does one thing at a time.
	queues := newModelQueues()
	// Campaigns borrow both for one call that happens BEFORE a campaign exists: drafting the
	// new-campaign form from its notes. That call queues under the empty campaign id.
	campaigns := NewCampaignService(st, settings, queues)
	// CanonService borrows settings for the KoboldCpp client, so canon token counts use the
	// loaded model's own tokeniser. Settings must therefore start first.
	canon := NewCanonService(st, settings, queues)
	cast := NewCastService(st)

	portraits := NewPortraitService(st)
	themes := NewThemeService(st)
	characters := NewCharacterService(st, settings, queues)
	// Places borrow the queue set only to refuse travel mid-turn: travel writes a line into
	// the transcript a turn in flight is already reading. No model call of its own.
	places := NewPlaceService(st, queues, settings)
	// Items never call a model: an item's mechanical arm is derived from the row at read
	// time, so nothing here needs the queue.
	items := NewItemService(st)
	objectives := NewObjectiveService(st)
	// Threats are authored like canon and move in play like a fact, which is why they are
	// not behind CanonService: that service's defining property is that what it owns never
	// decays. No model and no queue, like objectives and items.
	threats := NewThreatService(st)
	// The review: what the chronicler suggested, and what the player did about it. No model
	// call of its own — it only ever turns an existing proposal into a row.
	proposals := NewProposalService(st)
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
			application.NewService(places),
			application.NewService(items),
			application.NewService(objectives),
			application.NewService(threats),
			application.NewService(proposals),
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
