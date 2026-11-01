package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ipg/internal/store"
)

// TestLiveMemory runs extraction, embedding and recall against a real server. It needs
// IPG_LLM_URL (KoboldCpp with --embeddingsmodel for the dense half) and takes a few minutes.
//
// The story: Odo the barkeep tells Aria to ask for Captain Brannoc at the north gate, then goes
// to the cellar. Mira sits down and whispers that the caravan carries the stolen Sunstone of
// Varra. Sixteen messages of small talk follow, so the early ones leave the verbatim history.
// Checks: the needle (Brannoc) comes back through recall for Odo, and the secret reaches Mira's
// prompt and never Odo's.
func TestLiveMemory(t *testing.T) {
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
	status, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: url})
	if err != nil || !status.Connected {
		t.Fatalf("connection: %+v %v", status, err)
	}
	q := NewModelQueue()
	chat := NewChatService(st, settings, q)
	saveTrackerOptions(ctx, st, TrackerOptions{})
	mo := defaultMemoryOptions()
	mo.Auto = false
	mo.KeepRecent = 8
	mo.RecentBudget = 120 // small, so old facts must come back through ranked recall
	saveMemoryOptions(ctx, st, mo)

	w, _ := st.CreateWorld(ctx, "Varra", "A trade kingdom of caravans and old relics.")
	aria, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Aria", Description: "A sellsword looking for work."}, "")
	st.SetPlayer(ctx, w.ID, aria.ID)
	odo, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Odo", Description: "The barkeep of the Gilded Eel, friendly and nosy."}, "")
	mira, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Mira", Description: "A hooded informant with many secrets."}, "")
	sc, _ := st.OpenScene(ctx, w.ID)

	say := func(role, speakerID, name, text string) {
		if _, err := st.AppendMessage(ctx, store.NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: role,
			SpeakerID: speakerID, SpeakerName: name, Swipes: []string{text}}); err != nil {
			t.Fatal(err)
		}
	}
	player := func(s string) { say(store.RolePlayer, aria.ID, "Aria", s) }
	narr := func(s string) { say(store.RoleNarrator, "", "Narrator", s) }

	st.SetPresence(ctx, w.ID, sc.ID, odo.ID, true)
	player("*I push into the Gilded Eel and lean on the bar.* Evening. I'm looking for paid work, the kind that needs a sword.")
	say(store.RoleCharacter, odo.ID, "Odo", "*Odo wipes a mug.* Work? There's a merchant caravan hiring guards. Forty silver for the run to Ashford, half up front.")
	player("Forty silver. Who do I talk to?")
	say(store.RoleCharacter, odo.ID, "Odo", "It leaves from the north gate at dawn. Ask for Captain Brannoc, big man with a burned ear. Tell him Odo sent you.")
	player("Brannoc, north gate, dawn. Got it. *I slide a coin over.* An ale, too.")
	say(store.RoleCharacter, odo.ID, "Odo", "*He pours.* On the house if you bring me back gossip from Ashford.")
	player("Deal. *I drink.*")
	narr("Odo hefts an empty keg onto his shoulder and disappears down the cellar stairs, whistling.")
	st.SetPresence(ctx, w.ID, sc.ID, odo.ID, false)
	st.SetPresence(ctx, w.ID, sc.ID, mira.ID, true)
	narr("A hooded woman slides onto the stool beside Aria while the barkeep is gone.")
	say(store.RoleCharacter, mira.ID, "Mira", "*She leans close and whispers.* That caravan isn't carrying cloth. It carries the Sunstone of Varra, stolen from the temple vault. Don't breathe a word to the barkeep.")
	player("*I keep my voice low.* Why tell me?")
	say(store.RoleCharacter, mira.ID, "Mira", "Because the temple wants it back, and I want someone inside that caravan who owes me. Meet me at the Ashford bridge.")
	player("Fine. I'll keep quiet and watch the cargo.")
	say(store.RoleCharacter, mira.ID, "Mira", "*She smiles and pulls her hood lower.* Good. You never saw me.")
	player("*I finish the ale.* Never.")
	narr("The fire crackles. Somewhere a dog barks.")
	small := []string{
		"Cold night. Do they rent rooms here?", "Upstairs, the second door. It creaks.",
		"I'll check my boots before bed; the left one leaks.", "Rain drums on the shutters.",
		"Does the cook make anything besides stew?", "Bread, if you ask nicely.",
		"I sharpen my sword by the fire.", "The whetstone rasps in a slow rhythm.",
		"How far is it to the river from here?", "Half a day on foot, they say.",
		"I count my coins: twelve copper left.", "A drunk sings off-key in the corner.",
		"I hum along, badly.", "Someone throws a crust at the singer.",
		"I yawn and head upstairs.", "The candle gutters as the door creaks shut.",
	}
	for i, s := range small {
		if i%2 == 0 {
			player(s)
		} else {
			narr(s)
		}
	}

	ms := NewMemoryService(chat)
	start := time.Now()
	v, err := ms.ExtractNow(ctx, w.ID)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	t.Logf("extracted %d events in %s; embeddings=%v (%s) embedded=%d unread=%d",
		len(v.Events), time.Since(start).Round(time.Second), v.Status.Embeddings, v.Status.EmbedModel, v.Status.Embedded, v.Status.Unread)
	for i := len(v.Events) - 1; i >= 0; i-- {
		e := v.Events[i]
		t.Logf("  [%d-%d] imp=%d persist=%v kind=%s witnesses=%v :: %s", e.FromIdx, e.ToIdx, e.Importance, e.Persist, e.Kind, e.WitnessNames, e.Text)
	}
	for _, g := range v.Suggestions {
		t.Logf("  suggestion: %s %q (%s)", g.Kind, g.Name, g.Note)
	}

	check := func(who, id, query string) DebugQuery {
		d, err := ms.Debug(ctx, w.ID, id, query)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("--- %s asks %q (dense=%v, fts=%s)", who, query, d.Dense, d.FTS)
		for _, h := range d.Hits {
			t.Logf("  %-8s score=%.3f dense=%d sparse=%d :: %s", h.Section, h.Score, h.DenseRank, h.SparseRank, h.Event.Text)
		}
		return d
	}
	text := func(d DebugQuery) string { return strings.ToLower(d.Recent + "\n" + d.Recall) }

	d := check("Odo", odo.ID, "Who was I supposed to send to the caravan, and where does it leave?")
	if !strings.Contains(text(d), "brannoc") {
		t.Errorf("needle: Odo's memory blocks do not mention Brannoc")
	}
	if strings.Contains(text(d), "sunstone") {
		t.Errorf("witness leak: Odo recalls the Sunstone")
	}
	for _, h := range d.Hits {
		if strings.Contains(strings.ToLower(h.Event.Text), "sunstone") {
			t.Errorf("witness leak: a Sunstone event is even a candidate for Odo")
		}
	}
	d = check("Mira", mira.ID, "What is the caravan really carrying?")
	if !strings.Contains(text(d), "sunstone") {
		t.Errorf("Mira's memory blocks do not mention the Sunstone")
	}
	check("Aria", aria.ID, "the bridge at Ashford")

	// The real prompts and real answers.
	for _, who := range []store.Character{odo, mira} {
		chat.SetPresent(ctx, w.ID, who.ID, true)
		p, err := chat.Preview(ctx, w.ID, who.ID)
		if err != nil {
			t.Fatal(err)
		}
		all, _ := json.Marshal(p.Messages)
		has := strings.Contains(strings.ToLower(string(all)), "sunstone")
		t.Logf("%s's prompt: %d tokens, %d messages ghosted, mentions the Sunstone: %v", who.Name, p.Tokens, p.Ghosted, has)
		if who.ID == odo.ID && has {
			t.Errorf("Odo's prompt carries the Sunstone")
		}
	}
	for _, ask := range []struct {
		who  store.Character
		line string
	}{
		{odo, "Odo, what's that caravan really carrying? And who did you tell me to ask for?"},
		{mira, "Mira, remind me: what's in the caravan, and where do we meet?"},
	} {
		cv, err := chat.Send(ctx, w.ID, ask.line, ask.who.ID)
		if err != nil {
			t.Fatalf("send: %v", err)
		}
		last := cv.Messages[len(cv.Messages)-1]
		t.Logf("Aria: %s\n%s: %s", ask.line, last.SpeakerName, last.Content)
	}
}
