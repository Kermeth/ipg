package main

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/store"
)

// The whole compose path against a live model, both chained calls in one queue slot: write
// notes, structure them, and confirm the fields and the reading come back together.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveCompose -v
//
// The agent's own live test covers whether the composition is any good. This covers what only
// the service can be wrong about: that the two calls share one slot, that the reader is run
// over the composed card rather than the stale one, and that the fields survive a reading
// that fails.
func TestLiveComposeFillsTheCardAndReadsIt(t *testing.T) {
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
	characters := NewCharacterService(st, settings, newModelQueues())

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "The Hollow Crown", CharacterName: "Trancos",
		Brief: "A kingdom rots from its capital outward.",
	})
	if err != nil {
		t.Fatal(err)
	}
	npc, err := st.CreateNPC(ctx, c.ID, "Torvin", "", "")
	if err != nil {
		t.Fatal(err)
	}

	const notes = "Torvin. Blacksmith, third generation at the Hollow Forge until he lost it to " +
		"the guild over a debt he never signed for. Burned as a boy and will not stand near an " +
		"open flame. Talks in short sentences. Thick through the shoulders, two fingers short on " +
		"the left hand. Wants the forge back, and blames the player for bringing the guild's writ."

	start := time.Now()
	got, err := characters.Compose(ctx, ComposeInput{
		CampaignID: c.ID, CharacterID: npc.ID, Name: "Torvin", Kind: store.KindNPC,
		Notes: notes,
	})
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	if got.ErrorCode != "" {
		t.Fatalf("errorCode = %q", got.ErrorCode)
	}
	t.Logf("composed in %v — %d fields, disposition %d %q",
		time.Since(start).Round(time.Millisecond),
		len(got.Fields), got.Disposition, got.DispositionReason)
	for _, f := range got.Fields {
		t.Logf("   %-14s %s", f.Key+":", f.Proposed)
	}

	if len(got.Fields) < 4 {
		t.Errorf("only %d fields were filed from a full sketch", len(got.Fields))
	}
	// Nothing has been written: Compose proposes, exactly as Infer does.
	card, err := characters.Card(ctx, c.ID, npc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !card.Empty() {
		t.Errorf("Compose wrote to the card: %+v", card)
	}

	// The reading rode along on the same slot, and it read the COMPOSED card — a reader run
	// over the stored one would have had nothing to work with, since the card is still empty.
	if got.Proposals.ErrorCode != "" {
		t.Errorf("the reading half failed: %q", got.Proposals.ErrorCode)
	} else if len(got.Proposals.Traits) == 0 {
		t.Error("no traits from a sketch full of them")
	}
	for _, p := range got.Proposals.Traits {
		t.Logf("   trait %+d %-18s %s", p.Polarity, p.Slug, p.Why)
	}
	// The notes end by naming a want. It reaches here only because the COMPOSER is asked for
	// goals too and its answer wins: the reader sees the eight card fields, and none of them
	// is a want, so before that it came back empty every time.
	t.Logf("   long-term:  %q", got.Proposals.LongTermGoal)
	t.Logf("   short-term: %q", got.Proposals.ShortTermGoal)
	if strings.TrimSpace(got.Proposals.LongTermGoal) == "" {
		t.Error("the notes state an ambition and no long-term goal came back")
	}
}

// Composing a character who has no row yet is the commonest use of the button, and the path
// with the most to get wrong: no existing traits to read, no goals to replace, no ownership
// check to pass.
func TestLiveComposeForACharacterThatDoesNotExistYet(t *testing.T) {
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
	characters := NewCharacterService(st, settings, newModelQueues())

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}

	got, err := characters.Compose(ctx, ComposeInput{
		CampaignID: c.ID,
		Kind:       store.KindNPC,
		Notes: "A road warden called Mera. Broad, sunburnt, laughs too loud. Took the post " +
			"after her brother died on the same road and has never said so out loud.",
	})
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	if got.ErrorCode != "" {
		t.Fatalf("errorCode = %q", got.ErrorCode)
	}
	var named bool
	for _, f := range got.Fields {
		t.Logf("%-14s %s", f.Key+":", f.Proposed)
		if f.Key == "name" {
			named = true
			if !strings.EqualFold(f.Proposed, "Mera") {
				t.Errorf("name = %q, want Mera", f.Proposed)
			}
		}
	}
	if !named {
		t.Error("the notes name her and no name row came back")
	}
	if len(got.Proposals.Traits) == 0 && got.Proposals.ErrorCode == "" {
		t.Log("no traits for an unsaved character (allowed, but the reading still ran)")
	}
}

// Import then compose, which is the reason Import returns notes at all.
//
// A SillyTavern card has three descriptive fields where this app has eight, so a direct
// mapping leaves five empty and puts the whole description in Background. This is the check
// that one click fixes that — and the only way to see it, since whether a model can split a
// paragraph into appearance and manner is not something a unit test can answer.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveImportThenCompose -v
func TestLiveImportThenCompose(t *testing.T) {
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
	characters := NewCharacterService(st, settings, newModelQueues())

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}

	const raw = `{"name":"Torvin","description":"Torvin is a greying smith with burn-scarred ` +
		`forearms and two fingers missing from his left hand. Three generations of his family ` +
		`worked the Hollow Forge until the guild took it over a debt he never signed for. He ` +
		`will not stand near an open flame, and has never told anyone why. His daughter Mira ` +
		`writes to him from the capital and he has not answered once.",` +
		`"personality":"brusque, secretive, loyal","mes_example":"Empty pockets do not pay for steel."}`
	imported, err := characters.Import(ctx, "data:application/json;base64,"+
		base64.StdEncoding.EncodeToString([]byte(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if imported.ErrorCode != "" {
		t.Fatalf("import errorCode = %q", imported.ErrorCode)
	}

	// What the direct mapping alone leaves behind, and the reason for all of this.
	var blankBefore int
	for _, f := range (&imported.Card).Fields() {
		if strings.TrimSpace(*f) == "" {
			blankBefore++
		}
	}
	t.Logf("direct mapping filled %d of 8 fields", 8-blankBefore)

	got, err := characters.Compose(ctx, ComposeInput{
		CampaignID: c.ID, Name: imported.Name, Kind: store.KindNPC,
		Notes: imported.Notes, Card: imported.Card,
	})
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	if got.ErrorCode != "" {
		t.Fatalf("errorCode = %q", got.ErrorCode)
	}

	filled := map[string]string{}
	for _, f := range got.Fields {
		t.Logf("%-14s %s", f.Key+":", f.Proposed)
		filled[f.Key] = f.Proposed
	}
	// The five the direct mapping can never reach. Appearance and relationships are stated
	// outright in the description; a card that leaves them empty has not been improved.
	for _, key := range []string{"appearance", "relationships"} {
		if strings.TrimSpace(filled[key]) == "" {
			t.Errorf("%q is still empty after composing, and the description states it", key)
		}
	}
	if len(got.Fields) <= 8-blankBefore {
		t.Errorf("composing produced %d fields, no better than the %d the mapping already had",
			len(got.Fields), 8-blankBefore)
	}
}
