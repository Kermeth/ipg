package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/store"
)

// TestLiveConceive invents characters in a small world whose lore names a guild and a
// custom that appear nowhere else, and logs each card. It reports whether the lore reached
// the card (the guild's name used), and fails on errors, on a missing name or description,
// and on a name that is already the cast's.
func TestLiveConceive(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	settings := NewSettingsService(st)
	if _, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: url}); err != nil {
		t.Fatal(err)
	}
	mo := defaultMemoryOptions()
	mo.Auto = false
	saveMemoryOptions(ctx, st, mo)
	chat := NewChatService(st, settings, NewModelQueue())
	chars := NewCharacterService(st)

	w, _ := st.CreateWorld(ctx, "Saltmarsh", "A drowned port city of canals, smugglers and fading noble houses.")
	aria, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Aria", Description: "A merchant heiress."}, "")
	st.SetPlayer(ctx, w.ID, aria.ID)
	odo, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Odo", Description: "Odo runs the Gilded Eel, a canal-side tavern.", Core: "the barkeep of the Gilded Eel; chatty, nosy; talks in gossip"}, "")
	eel, _ := st.CreateLocation(ctx, w.ID, "The Gilded Eel", "A canal-side tavern.", 100, 100)
	st.SetCharacterLocation(ctx, odo.ID, eel.ID)
	book, _ := st.CreateLorebook(ctx, defaultBook(w.ID, "Saltmarsh"))
	st.SaveLoreEntry(ctx, store.LoreEntry{LorebookID: book.ID, Title: "The Lantern Guild", Enabled: true,
		Keys: []string{"smuggler", "smugglers", "debt", "guild"}, Position: "before", Logic: "and_any", WholeWords: true,
		Content: "The Lantern Guild controls every smuggler in Saltmarsh. Its members carry a green glass lantern charm; a debt to the Guild is paid in favours, and a member who breaks faith has the charm smashed at their feet."})

	cases := []struct {
		label string
		req   ConceiveRequest
	}{
		{"idea", ConceiveRequest{Idea: "a retired knight who now bakes bread and owes the smugglers money"}},
		{"traits", ConceiveRequest{Traits: map[string]int{"role": 3, "want": 1, "flaw": 0, "quirk": 1, "secret": 5, "voice": 6}, PlaceID: eel.ID}},
		{"bond", ConceiveRequest{Idea: "Odo's estranged daughter", BondTo: "Odo", Bond: "his daughter, who left home"}},
	}
	for _, tc := range cases {
		c, err := chat.Conceive(ctx, w.ID, tc.req)
		if err != nil {
			t.Fatalf("%s: %v", tc.label, err)
		}
		f := c.Fields
		t.Logf("--- %s: %s\ncore: %s\n%s\npersonality: %s\nstrengths %v weaknesses %v\nexamples:\n%s\noutfit: %s\ninventory: %v\nbonds: %+v\npast: %+v",
			tc.label, f.Name, f.Core, f.Description, f.Personality, f.Strengths, f.Weaknesses, f.MesExample, c.Outfit, c.Inventory, f.Bonds, c.Backstory)
		if f.Name == "" || f.Description == "" {
			t.Errorf("%s: no name or description", tc.label)
		}
		if strings.EqualFold(f.Name, "Odo") || strings.EqualFold(f.Name, "Aria") {
			t.Errorf("%s: a cast name was reused", tc.label)
		}
		all := strings.ToLower(f.Description + f.Personality + c.Outfit + strings.Join(c.Inventory, " "))
		for _, p := range c.Backstory {
			all += strings.ToLower(p.Text)
		}
		t.Logf("%s: lore used (lantern): %v", tc.label, strings.Contains(all, "lantern"))
	}

	// Adopting the bakery knight: stored, placed, past written.
	c, err := chat.Conceive(ctx, w.ID, ConceiveRequest{Idea: "a fishwife who sells at the Gilded Eel's door", PlaceID: eel.ID})
	if err != nil {
		t.Fatal(err)
	}
	ad, err := chat.AdoptCharacter(ctx, w.ID, c, false)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := chars.Get(ctx, ad.Character.ID)
	t.Logf("adopted %s at %q, appearance %q, outfit tags %q", got.Name, got.LocationID, got.Appearance, got.OutfitTags)
}

// TestLiveSparks proposes people for a small world twice (no wish, then a wish) and logs the
// cards. It fails on errors and on fewer than two usable cards.
func TestLiveSparks(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	settings := NewSettingsService(st)
	if _, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: url}); err != nil {
		t.Fatal(err)
	}
	mo := defaultMemoryOptions()
	mo.Auto = false
	saveMemoryOptions(ctx, st, mo)
	chat := NewChatService(st, settings, NewModelQueue())
	w, _ := st.CreateWorld(ctx, "Saltmarsh", "A drowned port city of canals, smugglers and fading noble houses.")
	aria, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Aria", Description: "A merchant heiress."}, "")
	st.SetPlayer(ctx, w.ID, aria.ID)
	odo, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Odo", Description: "Odo runs the Gilded Eel.", Core: "the barkeep of the Gilded Eel; chatty, nosy; talks in gossip"}, "")
	eel, _ := st.CreateLocation(ctx, w.ID, "The Gilded Eel", "A canal-side tavern.", 100, 100)
	st.CreateLocation(ctx, w.ID, "Old Lighthouse", "A dark tower at the harbour mouth.", 300, 100)
	st.CreateLocation(ctx, w.ID, "Fishmarket", "Stalls under sailcloth.", 200, 200)
	st.SetCharacterLocation(ctx, odo.ID, eel.ID)
	st.AddThread(ctx, store.Thread{WorldID: w.ID, Text: "Someone is lighting the old lighthouse at night", Status: store.ThreadOpen})
	book, _ := st.CreateLorebook(ctx, defaultBook(w.ID, "Saltmarsh"))
	st.SaveLoreEntry(ctx, store.LoreEntry{LorebookID: book.ID, Title: "The Lantern Guild", Enabled: true,
		Keys: []string{"lantern guild", "guild", "smuggler"}, Position: "before", Logic: "and_any", WholeWords: true,
		Content: "The Lantern Guild controls every smuggler in Saltmarsh. Its members carry a green glass lantern charm; a debt to the Guild is paid in favours, and a member who breaks faith has the charm smashed at their feet."})
	st.SaveLoreEntry(ctx, store.LoreEntry{LorebookID: book.ID, Title: "House Merrow", Enabled: true,
		Keys: []string{"merrow"}, Position: "before", Logic: "and_any", WholeWords: true,
		Content: "House Merrow is the oldest noble family of Saltmarsh, now penniless and selling its heirlooms in secret. Its crest is a drowned bell."})
	for _, hint := range []string{"", "someone from the Lantern Guild"} {
		sparks, err := chat.SuggestCharacters(ctx, w.ID, hint, nil)
		if err != nil {
			t.Fatalf("%q: %v", hint, err)
		}
		for _, s := range sparks {
			t.Logf("[%q] %s %s %s — %s | place %q (%s) | with %q: %s", hint, s.Direction, s.Emoji, s.Name, s.Pitch, s.Place, s.PlaceID, s.With, s.Bond)
		}
		if len(sparks) < 2 {
			t.Errorf("%q: %d cards", hint, len(sparks))
		}
	}
}

// TestLiveRefine reworks two fields of a card and holds a three-question interview, logging
// everything. It fails on errors and on an interview answer that speaks for the player.
func TestLiveRefine(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	settings := NewSettingsService(st)
	if _, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: url}); err != nil {
		t.Fatal(err)
	}
	mo := defaultMemoryOptions()
	mo.Auto = false
	saveMemoryOptions(ctx, st, mo)
	chat := NewChatService(st, settings, NewModelQueue())
	w, _ := st.CreateWorld(ctx, "Saltmarsh", "A drowned port city of canals, smugglers and fading noble houses.")
	aria, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Aria", Description: "A merchant heiress."}, "")
	st.SetPlayer(ctx, w.ID, aria.ID)
	f := store.CharacterFields{Name: "Wren Hollis",
		Description: "Who: 41, keeper of the Old Lighthouse, widowed, lives alone with a one-eyed cat.\nLook: weathered, grey braid, burn scar on her left hand.\nTells: talks to the lamp; never turns her back to the sea.\nWants: to find out who lights the lamp on nights she does not.",
		Personality: "Wary, dry and patient. Kind to animals, curt with people.",
		Core:        "the lighthouse keeper; wary, dry, patient; talks in short weather-worn sentences"}
	for _, r := range []struct{ field, instr string }{{"core", "make her warmer and funnier"}, {"examples", "show her humour and her fear of the sea"}} {
		got, err := chat.Rework(ctx, w.ID, ReworkRequest{Fields: f, Field: r.field, Instruction: r.instr})
		if err != nil {
			t.Fatalf("%s: %v", r.field, err)
		}
		t.Logf("rework %s (%s):\n%s", r.field, r.instr, got)
		if r.field == "examples" {
			f.MesExample = got
		}
	}
	var lines []InterviewLine
	for _, q := range []string{"Evening. Are you the keeper here?", "Someone said the lamp burns on nights you're away.", "Do you need help?"} {
		lines = append(lines, InterviewLine{Player: true, Text: q})
		a, err := chat.Interview(ctx, w.ID, InterviewRequest{Fields: f, Lines: lines})
		if err != nil {
			t.Fatalf("interview: %v", err)
		}
		t.Logf("Aria: %s\nWren: %s", q, a)
		if strings.Contains(a, "\nAria:") {
			t.Errorf("the answer speaks for the player")
		}
		lines = append(lines, InterviewLine{Text: a})
	}
}

// TestLiveFleshOut fleshes out a thin card with and without a hint and logs the result. It
// fails on errors, on a changed name and on a card that drops what the thin one said.
func TestLiveFleshOut(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	settings := NewSettingsService(st)
	if _, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: url}); err != nil {
		t.Fatal(err)
	}
	mo := defaultMemoryOptions()
	mo.Auto = false
	saveMemoryOptions(ctx, st, mo)
	chat := NewChatService(st, settings, NewModelQueue())
	w, _ := st.CreateWorld(ctx, "Saltmarsh", "A drowned port city of canals, smugglers and fading noble houses.")
	aria, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Aria", Description: "A merchant heiress."}, "")
	st.SetPlayer(ctx, w.ID, aria.ID)
	mara, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Mara", Description: "Mara is a sailor. She is grumpy and has a parrot."}, "")
	for _, hint := range []string{"", "she secretly writes poetry"} {
		c, err := chat.FleshOut(ctx, w.ID, mara.ID, hint)
		if err != nil {
			t.Fatalf("%q: %v", hint, err)
		}
		f := c.Fields
		t.Logf("--- hint %q: %s\ncore: %s\n%s\npersonality: %s\nexamples:\n%s\noutfit: %s\nbonds: %+v\npast: %+v",
			hint, f.Name, f.Core, f.Description, f.Personality, f.MesExample, c.Outfit, f.Bonds, c.Backstory)
		low := strings.ToLower(f.Description + f.Personality + f.Core)
		if f.Name != "Mara" || !strings.Contains(low, "sail") || !strings.Contains(low, "parrot") {
			t.Errorf("%q: the card lost what it said", hint)
		}
	}
}

// TestLiveFleshOutPlayer fleshes out a thin player card and logs it. It fails on errors, on a
// renamed player, and on example lines or a core written for the player.
func TestLiveFleshOutPlayer(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	settings := NewSettingsService(st)
	if _, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: url}); err != nil {
		t.Fatal(err)
	}
	mo := defaultMemoryOptions()
	mo.Auto = false
	saveMemoryOptions(ctx, st, mo)
	chat := NewChatService(st, settings, NewModelQueue())
	w, _ := st.CreateWorld(ctx, "Neon Bay", "A rain-soaked modern city of corporations, cops and smartphones.")
	me, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Jun", Description: "Jun is a courier. Has a scar on his hand."}, "")
	st.SetPlayer(ctx, w.ID, me.ID)
	c, err := chat.FleshOut(ctx, w.ID, me.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	f := c.Fields
	t.Logf("%s\n%s\nstrengths %v weaknesses %v\noutfit: %s\ninventory: %v\nbonds: %+v\npast: %+v",
		f.Name, f.Description, f.Strengths, f.Weaknesses, c.Outfit, c.Inventory, f.Bonds, c.Backstory)
	if f.Name != "Jun" || f.MesExample != "" || f.Core != "" || !strings.Contains(strings.ToLower(f.Description), "scar") {
		t.Errorf("player card = %+v", f)
	}
}
