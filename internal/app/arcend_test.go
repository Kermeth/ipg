package app

import (
	"strings"
	"testing"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

const oldGoal = "to learn the truth about the ledger"
const endLine = "Knows the truth and sleeps at night"

func endAnswer(next string) string {
	return `{"people":[{"name":"Mira","want_end":{"how":"achieved","text":"` + endLine + `","cites":["E2"]},"want":` + next + `}]}`
}

func wantTexts(v ArcView, kind string) []string {
	out := []string{}
	for _, e := range v.Live {
		if e.Kind == kind {
			out = append(out, e.Text)
		}
	}
	return out
}

func TestGoalEndsAndReopens(t *testing.T) {
	f := newChatFixture(t)
	_, mira, odo, _, ended := arcWorld(t, f)
	w := f.world.ID
	arcs := NewArcService(f.chat)
	// Two goals by hand: the older must not come back once the newer has ended.
	for _, g := range []string{"to sell the shop", oldGoal} {
		_, err := arcs.Add(f.ctx, w, mira, ArcRowInput{Kind: store.ArcWant, Text: g})
		must(t, err)
	}
	f.model.picks = []string{endAnswer("null")}
	_, err := f.chat.arcNext(f.ctx, w, false)
	must(t, err)
	v, err := arcs.View(f.ctx, w, mira)
	must(t, err)
	if len(v.Goals) != 1 || v.Goals[0].Kind != store.ArcAchieved || v.Goals[0].Text != oldGoal || len(v.Goals[0].CauseTexts) != 1 {
		t.Fatalf("goals = %+v", v.Goals)
	}
	if len(wantTexts(v, store.ArcWant)) != 0 || len(v.Live) != 1 || v.Live[0].AboutID != mira {
		t.Fatalf("live = %+v", v.Live)
	}
	if len(v.Earlier) != 1 || v.Earlier[0].Text != "to sell the shop" {
		t.Errorf("earlier = %+v", v.Earlier)
	}
	wants, err := f.st.LiveWants(f.ctx, w)
	must(t, err)
	if len(wants) != 0 {
		t.Errorf("still drives off-screen actions: %v", wants)
	}
	// Odo witnessed the cause, but what it did to Mira gives her goal away.
	p, err := f.chat.Preview(f.ctx, w, mira)
	must(t, err)
	if all := joinMessages(p.Messages); !strings.Contains(all, "Lately: "+endLine) || strings.Contains(all, oldGoal) {
		t.Errorf("mira's prompt:\n%s", all)
	}
	for _, id := range []string{odo, ""} {
		p, err := f.chat.Preview(f.ctx, w, id)
		must(t, err)
		if all := joinMessages(p.Messages); p.SpeakerName != "Mira" && (strings.Contains(all, endLine) || strings.Contains(all, oldGoal)) {
			t.Errorf("%q learned of the goal:\n%s", p.SpeakerName, all)
		}
	}

	v, err = arcs.ReopenWant(f.ctx, w, v.Goals[0].ID)
	must(t, err)
	if got := wantTexts(v, store.ArcWant); len(got) != 1 || got[0] != oldGoal || len(v.Live) != 1 || len(v.Goals) != 0 {
		t.Fatalf("reopened = %+v", v)
	}
	if _, err := arcs.ReopenWant(f.ctx, w, v.Live[0].ID); err == nil {
		t.Error("reopened a goal that had not ended")
	}
	// Reading the scene again brings back no second copy of it.
	must(t, f.st.DeleteArcPass(f.ctx, w, ended.ID))
	v, err = arcs.View(f.ctx, w, mira)
	must(t, err)
	n := 0
	for _, g := range wantTexts(v, store.ArcWant) {
		if g == oldGoal {
			n++
		}
	}
	if n != 1 {
		t.Errorf("after a re-read = %+v", v.Live)
	}
	wants, err = f.st.LiveWants(f.ctx, w)
	must(t, err)
	if wants[mira] != oldGoal {
		t.Errorf("current goal = %q", wants[mira])
	}
}

func TestGoalReopenedOverANewerOne(t *testing.T) {
	f := newChatFixture(t)
	_, mira, _, _, _ := arcWorld(t, f)
	arcs := NewArcService(f.chat)
	_, err := arcs.Add(f.ctx, f.world.ID, mira, ArcRowInput{Kind: store.ArcWant, Text: oldGoal})
	must(t, err)
	f.model.picks = []string{endAnswer(`{"text":"to open a bakery","cites":["E2"]}`)}
	_, err = f.chat.arcNext(f.ctx, f.world.ID, false)
	must(t, err)
	v, err := arcs.View(f.ctx, f.world.ID, mira)
	must(t, err)
	if got := wantTexts(v, store.ArcWant); len(got) != 1 || got[0] != "to open a bakery" {
		t.Fatalf("next goal = %v", got)
	}
	// A line the user has rewritten is theirs: it stays when the ending goes.
	line := wantTexts(v, store.ArcChange)
	for _, e := range v.Live {
		if e.Kind == store.ArcChange {
			_, err = arcs.Save(f.ctx, f.world.ID, e.ID, ArcRowInput{Kind: e.Kind, Text: "Sleeps well."})
			must(t, err)
		}
	}
	v, err = arcs.ReopenWant(f.ctx, f.world.ID, v.Goals[0].ID)
	must(t, err)
	if got := wantTexts(v, store.ArcWant); len(line) != 1 || len(got) != 1 || got[0] != oldGoal {
		t.Errorf("wants = %v", got)
	}
	if got := wantTexts(v, store.ArcChange); len(got) != 1 || got[0] != "Sleeps well." {
		t.Errorf("changes = %v", got)
	}
}

func TestGoalComesBackWhenTheSceneChanges(t *testing.T) {
	f := newChatFixture(t)
	_, mira, _, _, _ := arcWorld(t, f)
	arcs := NewArcService(f.chat)
	_, err := arcs.Add(f.ctx, f.world.ID, mira, ArcRowInput{Kind: store.ArcWant, Text: oldGoal})
	must(t, err)
	f.model.picks = []string{endAnswer("null")}
	_, err = f.chat.arcNext(f.ctx, f.world.ID, false)
	must(t, err)
	must(t, f.st.MarkWindowsDirty(f.ctx, f.world.ID, 0))
	v, err := arcs.View(f.ctx, f.world.ID, mira)
	must(t, err)
	if len(v.Goals) != 0 || len(v.Live) != 1 || v.Live[0].Text != oldGoal {
		t.Errorf("after the edit = %+v", v)
	}
}

func TestPinnedGoalNeverEnds(t *testing.T) {
	f := newChatFixture(t)
	_, mira, _, _, _ := arcWorld(t, f)
	arcs := NewArcService(f.chat)
	_, err := arcs.Add(f.ctx, f.world.ID, mira, ArcRowInput{Kind: store.ArcWant, Text: oldGoal, Pinned: true})
	must(t, err)
	f.model.picks = []string{endAnswer(`{"text":"to open a bakery","cites":["E2"]}`)}
	_, err = f.chat.arcNext(f.ctx, f.world.ID, false)
	must(t, err)
	v, err := arcs.View(f.ctx, f.world.ID, mira)
	must(t, err)
	if len(v.Goals) != 0 || len(v.Live) != 1 || v.Live[0].Text != oldGoal {
		t.Errorf("pinned = %+v", v)
	}
}

// Reading an old scene late must not end a goal that came after it, nor show it.
func TestEarlierSceneCannotEndALaterGoal(t *testing.T) {
	for _, byHand := range []bool{true, false} {
		f := newChatFixture(t)
		rw := consequenceWorld(t, f.chat, consequenceSeriesList()[0], consequenceHistory{facts: []string{betrayal, restitution}})
		w, mira := rw.world.ID, rw.id("Mira")
		spans, err := f.st.EndedScenes(f.ctx, w)
		must(t, err)
		arcs := NewArcService(f.chat)
		if byHand {
			_, err = arcs.Add(f.ctx, w, mira, ArcRowInput{Kind: store.ArcWant, Text: "to open a bakery"})
		} else {
			f.model.picks = []string{`{"people":[{"name":"Mira","want":{"text":"to open a bakery","cites":["E1"]}}]}`}
			err = f.chat.readArc(f.ctx, w, spans[1])
		}
		must(t, err)
		f.model.picks = []string{`{"people":[{"name":"Mira","want_end":{"how":"lost","text":"Gives up.","cites":["E1"]},"want":{"text":"to leave town","cites":["E1"]}}]}`}
		must(t, f.chat.readArc(f.ctx, w, spans[0]))
		if !byHand {
			for _, m := range f.model.lastRequest()["messages"].([]any) {
				if strings.Contains(m.(map[string]any)["content"].(string), "open a bakery") {
					t.Error("the earlier scene learned of a later goal")
				}
			}
		}
		v, err := arcs.View(f.ctx, w, mira)
		must(t, err)
		if got := wantTexts(v, store.ArcWant); len(v.Goals) != 0 || len(got) != 1 || got[0] != "to open a bakery" {
			t.Errorf("by hand %v: %+v", byHand, v)
		}
	}
}

// With every place taken by lines of the user's own, the goal still ends, without a line.
func TestGoalEndsAtCapacity(t *testing.T) {
	f := newChatFixture(t)
	_, mira, _, _, _ := arcWorld(t, f)
	arcs := NewArcService(f.chat)
	for _, s := range []string{"Collects shells", "Feeds the gulls", "Works at night", "Avoids the docks", "Sings badly"}[:prompt.MaxArcLines] {
		_, err := arcs.Add(f.ctx, f.world.ID, mira, ArcRowInput{Kind: store.ArcChange, Text: s})
		must(t, err)
	}
	_, err := arcs.Add(f.ctx, f.world.ID, mira, ArcRowInput{Kind: store.ArcWant, Text: oldGoal})
	must(t, err)
	f.model.picks = []string{endAnswer("null")}
	_, err = f.chat.arcNext(f.ctx, f.world.ID, false)
	must(t, err)
	v, err := arcs.View(f.ctx, f.world.ID, mira)
	must(t, err)
	if len(v.Live) != prompt.MaxArcLines || len(v.Goals) != 1 || v.Goals[0].Note != "" {
		t.Errorf("at capacity = %+v", v)
	}
}

func TestEndedGoalSurvivesImport(t *testing.T) {
	f := newChatFixture(t)
	_, mira, _, _, _ := arcWorld(t, f)
	arcs := NewArcService(f.chat)
	_, err := arcs.Add(f.ctx, f.world.ID, mira, ArcRowInput{Kind: store.ArcWant, Text: oldGoal})
	must(t, err)
	f.model.picks = []string{endAnswer("null")}
	_, err = f.chat.arcNext(f.ctx, f.world.ID, false)
	must(t, err)
	a, err := f.st.ExportWorld(f.ctx, f.world.ID)
	must(t, err)
	id, err := f.st.ImportWorld(f.ctx, a)
	must(t, err)
	cast, err := f.st.Characters(f.ctx, id)
	must(t, err)
	for _, c := range cast {
		if c.Name != "Mira" {
			continue
		}
		v, err := arcs.View(f.ctx, id, c.ID)
		must(t, err)
		if len(v.Goals) != 1 || len(v.Live) != 1 || v.Live[0].AboutID != c.ID || len(v.Earlier) != 0 {
			t.Fatalf("imported = %+v", v)
		}
		v, err = arcs.ReopenWant(f.ctx, id, v.Goals[0].ID)
		must(t, err)
		if len(v.Live) != 1 || v.Live[0].Text != oldGoal {
			t.Errorf("reopened = %+v", v.Live)
		}
	}
}
