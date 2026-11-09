package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"ipg/internal/store"
)

const householdCard = `The Thornwood household keeps the last inn on the mountain road.

Edda Thornwood (52) runs it with an iron hand: grey braid, flour to the elbows, a laugh like a
dropped pan. She lost her husband to the pass ten winters ago and has not forgiven the mountain.

Her son Bram (24) is a gentle giant who hauls the casks and carves birds for travellers' children.
He wants to leave for the lowland army, and cannot bring himself to tell his mother.

Wren (17) is the stable girl Edda took in as a foundling: quick, sharp-tongued, a thief before she
came here and still light-fingered. She worships Bram and pretends she doesn't.

Old Captain Varo, Edda's late husband's commander, once wrote them a letter blaming the family
for his death; they never speak of him.

{{user}} is a traveller snowed in at the inn.`

// TestLiveSplit imports a card of a household of three and checks it becomes three tidied
// characters with bonds between them (and not a fourth for the captain, who is only
// mentioned). IPG_LIVE_CARDS_DB re-tidies the cards of a real database through the same path,
// and logs whether any of them split.
func TestLiveSplit(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "split.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	settings := NewSettingsService(st)
	if _, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: url}); err != nil {
		t.Fatal(err)
	}
	chat := NewChatService(st, settings, NewModelQueue())
	w, _ := st.CreateWorld(ctx, "Varra", "A harsh mountain kingdom.")
	card, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Thornwood Inn - Snowed In", Description: householdCard}, "")
	res, err := chat.TidyCard(ctx, w.ID, card.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("split: %v, untidied: %v, lore %d", res.Split, res.Untidied, res.Lore)
	if len(res.Split) != 3 {
		t.Errorf("expected Edda, Bram and Wren, got %v", res.Split)
	}
	cast, _ := st.Characters(ctx, w.ID)
	for _, c := range cast {
		t.Logf("--- %s\ncore: %s\n%s", c.Name, c.Core, c.Description)
		for _, b := range c.Bonds {
			t.Logf("    bond: with %q (%+d): %s", b.With, b.Closeness, b.Bond)
		}
	}
	if path := os.Getenv("IPG_LIVE_CARDS_DB"); path != "" {
		retidyFrom(ctx, t, url, path)
	}
}
