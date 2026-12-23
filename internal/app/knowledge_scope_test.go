package app

import (
	"strings"
	"testing"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

func TestStoryStateByViewer(t *testing.T) {
	f := newChatFixture(t)
	ctx, id := f.ctx, f.world.ID
	mira, odo := f.npc(t, "Mira", ""), f.npc(t, "Odo", "")
	view, err := f.chat.SetPresent(ctx, id, mira.ID, true)
	must(t, err)
	_, err = f.chat.SetPresent(ctx, id, odo.ID, true)
	must(t, err)
	opts := loadTrackerOptions(ctx, f.st)
	opts.Positions = true
	must(t, saveTrackerOptions(ctx, f.st, opts))
	_, err = f.chat.SaveState(ctx, id, mira.ID, StateInput{
		Inventory: []string{"concealed jade"}, Mood: "alarmed", Relation: "owes a ransom", Closeness: -3,
		Outfit: "green cloak", Position: "beside the fireplace",
	})
	must(t, err)
	_, err = f.chat.SaveState(ctx, id, odo.ID, StateInput{Inventory: []string{"hidden coin"}, Relation: "private ally", Mood: "guilty"})
	must(t, err)
	_, err = f.chat.SaveState(ctx, id, view.PlayerID, StateInput{Inventory: []string{"sealed ledger"}, Mood: "uneasy"})
	must(t, err)
	_, err = f.chat.AddThread(ctx, id, ThreadInput{Text: "Locate the amber", Note: "In the pantry"})
	must(t, err)
	_, err = f.st.AddThread(ctx, store.Thread{WorldID: id, Text: "A rumour of pearls", Status: store.ThreadSeed, Origin: store.ThreadFromSeed, OpenedIdx: -1, ClosedIdx: -1})
	must(t, err)

	check := func(label, body string, miraOwn, odoOwn, playerOwn, narrator bool) {
		t.Helper()
		for term, want := range map[string]bool{
			"concealed jade": miraOwn, "alarmed": miraOwn, "owes a ransom": miraOwn, "closeness -3": miraOwn,
			"hidden coin": odoOwn, "private ally": odoOwn, "guilty": odoOwn,
			"sealed ledger": playerOwn, "uneasy": playerOwn, "Locate the amber": playerOwn, "In the pantry": playerOwn,
			"A rumour of pearls": narrator,
			"green cloak":        true, "beside the fireplace": true,
		} {
			if strings.Contains(body, term) != want {
				t.Errorf("%s visibility of %q, want %t", label, term, want)
			}
		}
	}
	for _, who := range []string{mira.ID, odo.ID, NarratorID} {
		p, err := f.chat.Preview(ctx, id, who)
		must(t, err)
		narrator := who == NarratorID
		check("preview "+who, joinMessages(p.Messages), narrator || who == mira.ID, narrator || who == odo.ID, narrator, narrator)
	}
	f.model.replies = []string{"Good morning.", "Good evening.", "I nod."}
	_, err = f.chat.Send(ctx, id, "Hello there.", mira.ID)
	must(t, err)
	check("send", f.model.lastPrompt(), true, false, false, false)
	_, err = f.chat.Regenerate(ctx, id)
	must(t, err)
	check("regenerate", f.model.lastPrompt(), true, false, false, false)
	_, err = f.chat.Impersonate(ctx, id)
	must(t, err)
	check("impersonate after Mira", f.model.lastPrompt(), false, false, true, false)

	// Visibility is local to the prompt. The panel and the next tracker
	// pass still need all inventories and all thread ids.
	f.model.picks = []string{`{"minutes":0,"characters":[],"arrived":[],"left":[]}`}
	state, err := f.chat.UpdateTrackers(ctx, id)
	must(t, err)
	for _, term := range []string{"concealed jade", "hidden coin", "sealed ledger", "Locate the amber", "A rumour of pearls"} {
		if !strings.Contains(f.model.lastPrompt(), term) {
			t.Errorf("tracker lost %q", term)
		}
	}
	if len(state.Threads) != 2 || len(trackerByName(state, "Mira").State.Inventory) != 1 {
		t.Fatal("filtering a reply changed stored state")
	}
}

func TestPrivateOpinionAndSharedChange(t *testing.T) {
	f := newChatFixture(t)
	_, mira, odo, _, _ := arcWorld(t, f)
	// Mira and Odo both saw E3 and E5. The player only saw E3.
	// E5 does not tell Odo what Mira privately concluded about him.
	f.model.picks = []string{strings.Replace(arcAnswer, `"cites":["E3"]`, `"cites":["E3","E5"]`, 1)}
	did, err := f.chat.arcNext(f.ctx, f.world.ID, false)
	must(t, err)
	if !did {
		t.Fatal("arc pass skipped")
	}
	for _, who := range []string{mira, odo, NarratorID} {
		p, err := f.chat.Preview(f.ctx, f.world.ID, who)
		must(t, err)
		body := joinMessages(p.Messages)
		if strings.Contains(body, "Has begun to trust") != (who == mira || who == odo) {
			t.Errorf("mixed-witness change for %s", who)
		}
		if strings.Contains(body, "suspects he is protecting someone") != (who == mira) {
			t.Errorf("private opinion for %s", who)
		}
	}
}

func TestMixedWitnessArcDoesNotSummarizePrivateCauses(t *testing.T) {
	owner := store.Character{ID: "mira", Name: "Mira"}
	row := store.ArcRow{CharacterID: owner.ID, PassID: "automatic", Kind: store.ArcChange, Text: "Changed by both incidents", Causes: []string{"public", "private"}}
	tag := row
	tag.Kind, tag.Text = store.ArcScar, "fears the cellar"
	st := arcState{changes: []store.ArcRow{row}, tags: []store.ArcRow{tag}}
	look := arcLook{self: "odo", known: map[string]bool{"public": true}, states: map[string]arcState{owner.ID: st}}
	check := func(label string, want bool) {
		t.Helper()
		c := look.dress(prompt.Character{Name: "Mira"}, owner)
		if (len(c.Lately) == 1) != want || (len(c.Weaknesses) == 1) != want {
			t.Errorf("%s lately=%v scars=%v want visible=%t", label, c.Lately, c.Weaknesses, want)
		}
	}
	check("partial witness", false)
	look.known["private"] = true
	check("full witness", true)
	look.known = nil
	look.self = owner.ID
	check("owner", true)
	if _, weak := earnedTags(st, nil); len(weak) != 1 {
		t.Fatal("the actual dice penalty disappeared")
	}
}
