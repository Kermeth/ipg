package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/store"
)

// The new-campaign form, end to end: notes in, four fields out, campaign created, notes kept.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveNewCampaignFromNotes -v
//
// The agent's own live test covers what the model writes. This covers the seam around it: that
// the call queues and returns through the service, that what comes back is directly usable as
// the create payload, and — the part that makes the feature more than a one-shot — that the
// notes survive into the two places the OTHER composers read them from.
func TestLiveNewCampaignFromNotes(t *testing.T) {
	url := os.Getenv("IPG_KOBOLD_URL")
	if url == "" {
		t.Skip("IPG_KOBOLD_URL not set")
	}
	ctx := context.Background()

	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.SetSetting(ctx, "kobold.endpoint", url); err != nil {
		t.Fatal(err)
	}
	settings := NewSettingsService(st)
	if err := settings.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	svc := NewCampaignService(st, settings, newModelQueues())

	in := DraftInput{
		NarrativeLang: "en",
		WorldNotes: "The kingdom is rotting from the capital outward. The crown stopped paying " +
			"the levy two winters ago, so the roads between towns are held by whoever got there " +
			"first — mostly the guilds, sometimes worse.",
		CharacterNotes: "Kess Varr. A sellsword who took guild money to cover her brother's debt " +
			"and has been working it off ever since. Good with a blade, worse with people.",
	}

	start := time.Now()
	got, err := svc.Draft(ctx, in)
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	took := time.Since(start)
	if got.ErrorCode != "" {
		t.Fatalf("Draft reported %s", got.ErrorCode)
	}
	t.Logf("drafted in %v\n  name:      %q\n  character: %q\n  brief:     %q\n  persona:   %q",
		took.Round(time.Millisecond), got.Name, got.CharacterName, got.Brief, got.Persona)

	// The form is unusable without these two: Create refuses a campaign with either missing,
	// so a button that leaves them blank has not filled the form in.
	if got.Name == "" || got.CharacterName == "" {
		t.Error("the two required fields came back empty, so the form still cannot be submitted")
	}
	// A click somebody waits on with the form in front of them. The composer, which writes
	// fifteen fields, measures 6.7-8.8s; four short ones should be comfortably under that.
	if took > 20*time.Second {
		t.Errorf("drafting took %v, which is a long time to sit on a form", took)
	}

	// And the draft goes straight back in as the create payload, which is the whole shape of
	// the feature: propose into the form, let the author edit, then submit what is on screen.
	sheet, err := svc.Create(ctx, store.NewCampaign{
		Name: got.Name, Brief: got.Brief, NarrativeLang: "en",
		CharacterName: got.CharacterName, Persona: got.Persona,
		WorldNotes: in.WorldNotes, CharacterNotes: in.CharacterNotes,
	})
	if err != nil {
		t.Fatalf("Create from the draft: %v", err)
	}
	if sheet.Campaign.Name != got.Name || sheet.Character.Name != got.CharacterName {
		t.Errorf("the campaign did not come back as drafted: %+v", sheet)
	}

	// The notes reached both composers' inputs. Without this the author retypes them.
	world, _ := st.WorldNotes(ctx, sheet.Campaign.ID)
	if !strings.Contains(world, "stopped paying") {
		t.Errorf("the world notes did not reach the loremaster's input: %q", world)
	}
	notes, _ := st.Notes(ctx, sheet.Character.ID)
	if !strings.Contains(notes, "Kess Varr") {
		t.Errorf("the character notes did not reach the composer's input: %q", notes)
	}
}
