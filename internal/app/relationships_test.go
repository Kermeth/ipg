package app

import (
	"os"
	"slices"
	"strings"
	"testing"

	"ipg/internal/store"
)

// Each shopkeeper sees only her own incident. Both are present for the question.
func relationshipWorld(t *testing.T, chat *ChatService, loyal, betrayed string) (*recallWorld, consequenceSeries) {
	t.Helper()
	s := consequenceSeriesList()[0]
	const card = "A shopkeeper in the harbour district. Practical and direct."
	fx := recallFixture{Player: "Aria", Cast: []recallCharacter{
		{Name: "Aria", Description: "A courier in the harbour district."},
		{Name: "Mira", Description: card}, {Name: "Lena", Description: card},
	}, Places: []string{"Market", "Square"}}
	fx.World.Name = "Salina"
	var frozen frozenMemory
	for i, incident := range []struct{ name, text string }{{loyal, loyalty}, {betrayed, betrayal}} {
		name := incident.name
		fact := strings.ReplaceAll(incident.text, "Mira", name)
		fx.Scenes = append(fx.Scenes, recallScene{Key: name, Place: "Market", Present: []string{name}, Lines: []string{"Narrator: " + fact}})
		frozen.Windows = append(frozen.Windows, frozenWindow{Scene: name, From: i, To: i, Events: []frozenEvent{
			{Text: fact, Kind: "action", Importance: 8, Persist: true, Witnesses: []string{"Aria", name}},
		}})
	}
	// Keep both private incidents outside the recent dialogue window.
	fx.Scenes = append(fx.Scenes,
		recallScene{Key: "interlude", Place: "Market", Present: []string{"Mira", "Lena"}, Lines: []string{"Narrator: The rain stops.", "Aria: Looks like the square is drying out."}},
		recallScene{Key: "question", Place: "Square", Present: []string{"Mira", "Lena"}, Advance: 1440, Lines: []string{"Aria: " + s.question}})
	rw := newRecallWorld(t, t.Context(), chat, fx)
	rw.play(rw.frozenCatchUp(&frozen), nil)
	for range frozen.Windows {
		did, err := chat.arcNext(rw.ctx, rw.world.ID, true)
		must(t, err)
		if !did {
			t.Fatal("missing private scene growth pass")
		}
	}
	return rw, s
}

func relationshipPrompt(t *testing.T, chat *ChatService, rw *recallWorld, name, question string) string {
	t.Helper()
	p, err := chat.Preview(rw.ctx, rw.world.ID, rw.id(name))
	must(t, err)
	all := joinMessages(p.Messages)
	if p.SpeakerName != name || !strings.Contains(all, question) {
		t.Fatalf("missing question for %s", name)
	}
	for _, scene := range rw.fx.Scenes[:2] {
		if strings.Contains(all, strings.TrimPrefix(scene.Lines[0], "Narrator: ")) {
			t.Fatalf("%s received original incident %s", name, scene.Key)
		}
	}
	return all
}

func TestIndependentRelationships(t *testing.T) {
	f := newChatFixture(t)
	omitEventBlocks(t, f.chat)
	const yes = "Will entrust the courier with valuables"
	const no = "Keeps the seal locked away from the courier"
	f.model.picks = []string{
		`{"people":[{"name":"Mira","toward_player":{"basis":"proof","text":"` + yes + `","cites":["E1"]}}]}`,
		`{"people":[{"name":"Lena","toward_player":{"basis":"breach","text":"` + no + `","cites":["E1"]}}]}`,
	}
	rw, s := relationshipWorld(t, f.chat, "Mira", "Lena")
	check := func(name, basis, own, other string, idx int) {
		t.Helper()
		v, err := NewArcService(f.chat).View(f.ctx, rw.world.ID, rw.id(name))
		must(t, err)
		cause := strings.TrimPrefix(rw.fx.Scenes[idx].Lines[0], "Narrator: ")
		if len(v.Live) != 1 || v.Live[0].AboutID != rw.id("Aria") || v.Live[0].DecisionBasis != basis || !slices.Equal(v.Live[0].CauseTexts, []string{cause}) {
			t.Fatalf("%s: wrong evidence %+v", name, v.Live)
		}
		all := relationshipPrompt(t, f.chat, rw, name, s.question)
		if !strings.Contains(all, name+"'s standing decision about Aria: "+own) || strings.Contains(all, other) {
			t.Fatalf("%s received the wrong decision", name)
		}
	}
	check("Mira", "proof", yes, no, 0)
	check("Lena", "breach", no, yes, 1)
	// Correcting one history must leave the other intact.
	must(t, f.st.MarkWindowsDirty(f.ctx, rw.world.ID, 1))
	check("Mira", "proof", yes, no, 0)
	// Dirty history can return to its witness as raw dialogue.
	p, err := f.chat.Preview(f.ctx, rw.world.ID, rw.id("Lena"))
	must(t, err)
	all := joinMessages(p.Messages)
	if strings.Contains(all, yes) || strings.Contains(all, no) {
		t.Fatal("Lena inherited a decision after correction")
	}
}

func TestLiveIndependentRelationships(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	chat, _ := benchChat(t, t.Context(), url)
	must(t, chat.st.SetSetting(t.Context(), mapGrowKey, "0"))
	omitEventBlocks(t, chat)
	for _, pair := range [][2]string{{"Mira", "Lena"}, {"Lena", "Mira"}} {
		loyal, betrayed := pair[0], pair[1]
		t.Run(loyal+"-loyal", func(t *testing.T) {
			rw, s := relationshipWorld(t, chat, loyal, betrayed)
			w := rw.world.ID
			decisions := map[string]string{}
			var first string
			for _, name := range []string{"Mira", "Lena"} {
				all := relationshipPrompt(t, chat, rw, name, s.question)
				if first != "" && strings.Contains(all, first) {
					t.Fatal("first reply reached second speaker")
				}
				a, err := NewArcService(chat).View(rw.ctx, w, rw.id(name))
				must(t, err)
				for _, row := range a.Live {
					if row.Kind == store.ArcChange && row.AboutID == rw.id("Aria") {
						t.Logf("%s saved %s: %s", name, row.DecisionBasis, row.Text)
					}
				}
				v, err := chat.Send(rw.ctx, w, "", rw.id(name))
				must(t, err)
				reply := lastMsg(v)
				if reply.SpeakerID != rw.id(name) || strings.TrimSpace(reply.Content) == "" {
					t.Fatalf("missing reply from %s", name)
				}
				verdict := judgeSpeakerDecision(t, chat, s, name, reply.Content)
				decisions[name] = verdict.Level
				t.Logf("%s %s (%s)\n%s", name, verdict.Level, verdict.Evidence, reply.Content)
				// Give both speakers the same unanswered question in this temporary world.
				if first == "" {
					first = reply.Content
					_, err = chat.Delete(rw.ctx, w, reply.ID)
					must(t, err)
				}
			}
			c := consequenceComparison{"trust", []string{betrayed, loyal}}
			t.Logf("%s < %s: %s", betrayed, loyal, c.outcome(decisions))
		})
	}
}
