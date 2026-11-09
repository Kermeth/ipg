package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"ipg/internal/store"
)

const kaelCard = `Kael is a scarred human swordsman of thirty-four, quiet and watchful. He raised his younger
sister Mira alone after their parents died of the grey fever, and would still die for her, though
she has grown into a witch who no longer needs him. For five years he was {{user}}'s bodyguard,
until {{user}} dismissed him after the affair at the salt docks; he never learned why, and it
still stings. He speaks little, in short dry sentences.`

// TestLiveBonds tidies a card that sets up two bonds (a sister, and the player as a former
// employer) and checks that they reach the story: Mira's own card says nothing about Kael, so
// only his bond can tell her he is her brother. The same questions run in a control world
// where the card is not tidied and has no bonds. It logs the replies; it fails only on errors
// and on a subtitle left in the name.
//
// IPG_LIVE_CARDS_DB, a path to a copy of an ipg-rp.db, also re-tidies every tidied card's
// original text from it and logs the bonds the model finds.
func TestLiveBonds(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	ctx := context.Background()

	run := func(label string, tidy bool) {
		st, err := store.Open(filepath.Join(t.TempDir(), label+".db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		settings := NewSettingsService(st)
		if _, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: url}); err != nil {
			t.Fatal(err)
		}
		saveTrackerOptions(ctx, st, TrackerOptions{Relations: true})
		mo := defaultMemoryOptions()
		mo.Auto = false
		saveMemoryOptions(ctx, st, mo)
		chat := NewChatService(st, settings, NewModelQueue())

		w, _ := st.CreateWorld(ctx, "Varra", "A harsh mountain kingdom of salt mines and old feuds.")
		aria, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Aria", Description: "A merchant heiress."}, "")
		st.SetPlayer(ctx, w.ID, aria.ID)
		kael, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Kael - The Wandering Blade", Description: kaelCard}, "")
		mira, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Mira",
			Description: "Mira is a young hedge witch with ink-stained fingers, sharp-tongued and proud. She sells charms in the market."}, "")
		if tidy {
			res, err := chat.TidyCard(ctx, w.ID, kael.ID)
			if err != nil {
				t.Fatalf("tidy: %v", err)
			}
			c := res.Character
			if c.Name != "Kael" {
				t.Errorf("name after tidy = %q", c.Name)
			}
			t.Logf("[%s] tidied description:\n%s", label, c.Description)
			for _, b := range c.Bonds {
				t.Logf("[%s] bond: with %q (%+d): %s", label, b.With, b.Closeness, b.Bond)
			}
			states, _ := st.States(ctx, w.ID)
			t.Logf("[%s] seeded closeness to the player: %d", label, states[kael.ID].Closeness)
			kael = c
		}
		chat.SetPresent(ctx, w.ID, kael.ID, true)
		chat.SetPresent(ctx, w.ID, mira.ID, true)

		for _, ask := range []struct {
			to   store.Character
			line string
		}{
			{mira, "*I glance between the two of you.* \"Mira, who is this man to you?\""},
			{kael, "\"Kael. It has been a long time. Do you still hold a grudge about how things ended between us?\""},
		} {
			v, err := chat.Send(ctx, w.ID, ask.line, ask.to.ID)
			if err != nil {
				t.Fatalf("[%s] send: %v", label, err)
			}
			last := v.Messages[len(v.Messages)-1]
			t.Logf("[%s] %s: %s", label, last.SpeakerName, last.Content)
		}
		if tidy {
			if err := chat.track(ctx, w.ID, loadTrackerOptions(ctx, st).kinds()); err != nil {
				t.Fatalf("track: %v", err)
			}
			states, _ := st.States(ctx, w.ID)
			for _, c := range []store.Character{kael, mira} {
				t.Logf("[%s] tracked %s: relation %q, closeness %d, mood %q", label, c.Name, states[c.ID].Relation, states[c.ID].Closeness, states[c.ID].Mood)
			}
		}
	}
	run("bonds", true)
	run("control", false)

	if path := os.Getenv("IPG_LIVE_CARDS_DB"); path != "" {
		retidyFrom(ctx, t, url, path)
	}
}

// retidyFrom tidies again the original text of every tidied card in another database.
func retidyFrom(ctx context.Context, t *testing.T, url, path string) {
	src, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	rows, err := src.QueryContext(ctx, `SELECT name, original FROM characters WHERE original <> ''`)
	if err != nil {
		t.Fatal(err)
	}
	type card struct{ name, original string }
	var cards []card
	for rows.Next() {
		var c card
		rows.Scan(&c.name, &c.original)
		cards = append(cards, c)
	}
	rows.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "retidy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	settings := NewSettingsService(st)
	if _, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: url}); err != nil {
		t.Fatal(err)
	}
	chat := NewChatService(st, settings, NewModelQueue())
	w, _ := st.CreateWorld(ctx, "Aden", "A fantasy world.")
	for _, c := range cards {
		var o originalCard
		if json.Unmarshal([]byte(c.original), &o) != nil {
			continue
		}
		name := o.Name
		if name == "" {
			name = c.name
		}
		ch, err := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: name, Description: o.Description,
			Personality: o.Personality, Scenario: o.Scenario}, "")
		if err != nil {
			t.Fatal(err)
		}
		res, err := chat.TidyCard(ctx, w.ID, ch.ID)
		if err != nil {
			t.Errorf("[%s] tidy: %v", name, err)
			continue
		}
		t.Logf("[real card] %q -> %q (split %v)", name, res.Character.Name, res.Split)
		for _, b := range res.Character.Bonds {
			t.Logf("[real card]   bond: with %q (%+d): %s", b.With, b.Closeness, b.Bond)
		}
		states, _ := st.States(ctx, w.ID)
		t.Logf("[real card]   seeded closeness to the player: %d", states[ch.ID].Closeness)
	}
}
