package app

import (
	"strings"
	"testing"

	"ipg/internal/store"
)

const tidyAnswer = `{"description": "Who: Niko, 19, an F-rank sorceress.\nLook: freckles, crooked black hair.",
 "personality": "Acts before she thinks.", "core": "F-rank sorceress; loud, reckless; talks in fragments",
 "strengths": ["spellcasting"], "weaknesses": ["reckless"], "examples": ["Quest complete!"],
 "outfit": "patched travel cloak", "inventory": ["5 coppers", "scroll"],
 "backstory": [{"text": "An old herbalist taught Niko three spells.", "importance": 6}]}`

func TestTidyCardReorganisesAndRestores(t *testing.T) {
	f := newChatFixture(t)
	niko, err := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{
		Name: "Niko", Description: "# Niko (19)\nMegumin + Luz | sorceress\nOkay, alright, so. My name's Niko.",
		Personality: "", MesExample: "",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{tidyAnswer}
	c, err := f.chat.TidyCard(f.ctx, f.world.ID, niko.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !c.HasOriginal || !strings.HasPrefix(c.Description, "Who: Niko") || c.Core == "" ||
		c.Strengths[0] != "spellcasting" || !strings.Contains(c.MesExample, "{{char}}: Quest complete!") {
		t.Fatalf("tidied = %+v", c)
	}
	states, _ := f.st.States(f.ctx, f.world.ID)
	if st := states[niko.ID]; st.Outfit != "patched travel cloak" || len(st.Inventory) != 2 {
		t.Errorf("state = %+v", st)
	}
	events, _ := f.st.Events(f.ctx, f.world.ID)
	if len(events) != 1 || events[0].Origin != store.OriginCard || len(events[0].Witnesses) != 1 || events[0].Witnesses[0] != niko.ID {
		t.Fatalf("events = %+v", events)
	}

	// A second tidy leaves an already tidied card alone and makes no call.
	calls := len(f.model.requests)
	if _, err := f.chat.TidyCard(f.ctx, f.world.ID, niko.ID); err != nil || len(f.model.requests) != calls {
		t.Errorf("second tidy: err %v, calls %d -> %d", err, calls, len(f.model.requests))
	}

	back, err := f.chars.RestoreCard(f.ctx, niko.ID)
	if err != nil {
		t.Fatal(err)
	}
	if back.HasOriginal || back.Description != niko.Description || back.Core != "" || len(back.Strengths) != 0 || back.MesExample != "" {
		t.Fatalf("restored = %+v", back)
	}
	if events, _ := f.st.Events(f.ctx, f.world.ID); len(events) != 0 {
		t.Errorf("backstory left behind: %+v", events)
	}
}

func TestTidyCardBadAnswerKeepsTheCard(t *testing.T) {
	f := newChatFixture(t)
	niko, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Niko", Description: "A sorceress."})
	f.model.picks = []string{"Sorry, I can't."}
	if _, err := f.chat.TidyCard(f.ctx, f.world.ID, niko.ID); err == nil {
		t.Fatal("a bad answer was not reported")
	}
	c, _ := f.chars.Get(f.ctx, niko.ID)
	if c.HasOriginal || c.Description != "A sorceress." {
		t.Errorf("card changed: %+v", c)
	}
}
