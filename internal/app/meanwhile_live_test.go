package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"ipg/internal/memory"
	"ipg/internal/store"
)

// TestLiveMeanwhileAndLore measures, against a real server, how similar related and unrelated
// text look to the embeddings model (to judge the semantic-lore threshold), and runs one
// meanwhile pass. It logs; it only fails on errors.
func TestLiveMeanwhileAndLore(t *testing.T) {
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
	chat := NewChatService(st, settings, NewModelQueue())

	entry := "The Temple of Varra guards sacred relics in a vault beneath the altar; its priests are sworn to silence."
	queries := map[string]string{
		"related":   "Mira says the priests keep something hidden under the altar and will never talk about it.",
		"loose":     "We should visit the temple tomorrow.",
		"unrelated": "I order another ale and ask the barkeep about the weather on the road to Ashford.",
	}
	client := settings.llmClient()
	emb, err := client.Embed(ctx, []string{entry})
	if err != nil {
		t.Fatal(err)
	}
	for name, q := range queries {
		qe, err := client.Embed(ctx, []string{q})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("similarity %-9s = %.3f  (%s)", name, memory.Cosine(emb.Vectors[0], qe.Vectors[0]), q)
	}

	// Meanwhile: Odo at the tavern and Mira at the temple, while Aria is on the road.
	w, _ := st.CreateWorld(ctx, "Varra", "A trade kingdom of caravans and old relics.")
	aria, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Aria", Description: "A sellsword."}, "")
	st.SetPlayer(ctx, w.ID, aria.ID)
	odo, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Odo", Description: "The barkeep of the Gilded Eel, friendly and nosy."}, "")
	mira, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Mira", Description: "A hooded informant working for the temple."}, "")
	eel, _ := st.CreateLocation(ctx, w.ID, "Gilded Eel", "A tavern.", 0, 0)
	temple, _ := st.CreateLocation(ctx, w.ID, "Temple", "The Temple of Varra.", 0, 0)
	road, _ := st.CreateLocation(ctx, w.ID, "North Road", "The caravan road.", 0, 0)
	st.Connect(ctx, w.ID, eel.ID, temple.ID, 15)
	st.Connect(ctx, w.ID, eel.ID, road.ID, 240)
	st.SetCharacterLocation(ctx, odo.ID, eel.ID)
	st.SetCharacterLocation(ctx, mira.ID, temple.ID)
	sc, _ := st.OpenScene(ctx, w.ID)
	st.SetSceneLocation(ctx, sc.ID, eel.ID)
	st.AppendMessage(ctx, store.NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: store.RolePlayer, SpeakerID: aria.ID, SpeakerName: "Aria", Swipes: []string{"I leave with the caravan."}})
	st.AddEvent(ctx, w.ID, store.NewEvent{Text: "Mira told Aria the caravan carries the stolen Sunstone of Varra.", Importance: 8, Witnesses: []string{aria.ID, mira.ID}, Clock: 480})
	st.AddEvent(ctx, w.ID, store.NewEvent{Text: "Odo sent Aria to Captain Brannoc for caravan work.", Importance: 4, Witnesses: []string{aria.ID, odo.ID}, Clock: 480})
	st.SetMeanwhileMark(ctx, w.ID, sc.ID, 480)
	next, _ := st.StartScene(ctx, w.ID, road.ID)
	st.SetCharacterLocation(ctx, aria.ID, road.ID)
	st.AdvanceClock(ctx, w.ID, 240)
	st.AppendMessage(ctx, store.NewMessage{WorldID: w.ID, SceneID: next.ID, Role: store.RoleSystem, Swipes: []string{"Aria travelled to North Road, taking 4 hours."}})

	ran, err := chat.meanwhile(ctx, w.ID)
	if err != nil || !ran {
		t.Fatalf("meanwhile: ran=%v err=%v", ran, err)
	}
	evs, _ := st.Events(ctx, w.ID)
	names := map[string]string{odo.ID: "Odo", mira.ID: "Mira", aria.ID: "Aria"}
	for _, e := range evs {
		if e.Origin == store.OriginMeanwhile {
			var wn []string
			for _, id := range e.Witnesses {
				wn = append(wn, names[id])
			}
			t.Logf("meanwhile (imp %d, witnesses %v): %s", e.Importance, wn, e.Text)
		}
	}
	for _, c := range []store.Character{odo, mira} {
		c2, _ := st.Character(ctx, c.ID)
		l, _ := st.Location(ctx, c2.LocationID)
		t.Logf("%s is now at %s", c.Name, l.Name)
	}
}
