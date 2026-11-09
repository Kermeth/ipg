package app

import (
	"strings"
	"testing"

	"ipg/internal/store"
)

// oneCard is the split call's answer for a card of one character.
const oneCard = `{"people": [{"name": "Niko", "plays": "yes"}]}`

const tidyAnswer = `{"description": "Who: Niko, 19, an F-rank sorceress.\nLook: freckles, crooked black hair.",
 "personality": "Acts before she thinks.", "core": "F-rank sorceress; loud, reckless; talks in fragments",
 "strengths": ["spellcasting"], "weaknesses": ["reckless"], "examples": ["Quest complete!"],
 "outfit": "patched travel cloak", "inventory": ["5 coppers", "scroll"],
 "backstory": [{"text": "An old herbalist taught Niko three spells.", "importance": 6}],
 "lore": [{"title": "Adventurer's Guild", "keys": ["guild", "rank"], "content": "Ranks run from F to S."}]}`

func TestTidyCardReorganisesAndRestores(t *testing.T) {
	f := newChatFixture(t)
	niko, err := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{
		Name: "Niko", Description: "# Niko (19)\nMegumin + Luz | sorceress\nOkay, alright, so. My name's Niko.",
		Personality: "", MesExample: "", Scenario: "A guild with ranks F to S.",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{oneCard, tidyAnswer}
	res, err := f.chat.TidyCard(f.ctx, f.world.ID, niko.ID)
	if err != nil {
		t.Fatal(err)
	}
	c := res.Character
	if !c.HasOriginal || !strings.HasPrefix(c.Description, "Who: Niko") || c.Core == "" ||
		c.Strengths[0] != "spellcasting" || !strings.Contains(c.MesExample, `{{char}}: "Quest complete!"`) {
		t.Fatalf("tidied = %+v", c)
	}
	if c.Scenario != "" || res.Lore != 1 || res.LoreBook != "From Niko's card" {
		t.Errorf("scenario %q, lore %d in %q", c.Scenario, res.Lore, res.LoreBook)
	}
	books, _ := f.st.Lorebooks(f.ctx, f.world.ID)
	entries, _ := f.st.WorldLore(f.ctx, f.world.ID)
	if len(books) != 1 || len(entries) != 1 || entries[0].Title != "Adventurer's Guild" || !entries[0].Enabled {
		t.Fatalf("books %+v, entries %+v", books, entries)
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
	if back.HasOriginal || back.Scenario != niko.Scenario || back.Description != niko.Description || back.Core != "" || len(back.Strengths) != 0 || back.MesExample != "" {
		t.Fatalf("restored = %+v", back)
	}
	if events, _ := f.st.Events(f.ctx, f.world.ID); len(events) != 0 {
		t.Errorf("backstory left behind: %+v", events)
	}
	if books, _ := f.st.Lorebooks(f.ctx, f.world.ID); len(books) != 0 {
		t.Errorf("card lore left behind: %+v", books)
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

func TestDeleteTakesWhatOnlyTheyHeld(t *testing.T) {
	f := newChatFixture(t)
	niko, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Niko", Description: "A sorceress."})
	f.model.picks = []string{oneCard, tidyAnswer}
	if _, err := f.chat.TidyCard(f.ctx, f.world.ID, niko.ID); err != nil {
		t.Fatal(err)
	}
	if book, err := f.chars.CardLore(f.ctx, niko.ID); err != nil || book != "From Niko's card" {
		t.Fatalf("card lore = %q, %v", book, err)
	}
	// Something she lived through with the player: it stays when she goes.
	v, _ := f.chat.View(f.ctx, f.world.ID)
	if _, err := f.st.AddEvent(f.ctx, f.world.ID, store.NewEvent{
		Kind: "other", Importance: 5, Text: "Niko set the barn on fire.", Witnesses: []string{niko.ID, v.PlayerID},
	}); err != nil {
		t.Fatal(err)
	}

	if err := f.chars.Delete(f.ctx, niko.ID, true); err != nil {
		t.Fatal(err)
	}
	events, _ := f.st.Events(f.ctx, f.world.ID)
	if len(events) != 1 || events[0].Text != "Niko set the barn on fire." {
		t.Errorf("events = %+v", events)
	}
	if books, _ := f.st.Lorebooks(f.ctx, f.world.ID); len(books) != 0 {
		t.Errorf("card lore left behind: %+v", books)
	}
}

func TestDeleteCanKeepTheCardsLore(t *testing.T) {
	f := newChatFixture(t)
	niko, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Niko", Description: "A sorceress."})
	f.model.picks = []string{oneCard, tidyAnswer}
	if _, err := f.chat.TidyCard(f.ctx, f.world.ID, niko.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.chars.Delete(f.ctx, niko.ID, false); err != nil {
		t.Fatal(err)
	}
	if books, _ := f.st.Lorebooks(f.ctx, f.world.ID); len(books) != 1 {
		t.Errorf("books = %+v", books)
	}
	if events, _ := f.st.Events(f.ctx, f.world.ID); len(events) != 0 {
		t.Errorf("her backstory stayed: %+v", events)
	}
}

func TestTidyCardKeepsBondsAndDropsTheSubtitle(t *testing.T) {
	f := newChatFixture(t)
	luna, err := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{
		Name: "Lunaria - The Royal Maid", Description: "{{user}}'s personal maid, a high elf.",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{oneCard, `{"description": "Who: Lunaria, a high elf maid.", "core": "royal maid; prim",
		"backstory": [{"text": "Lunaria watched {{user}} for a year.", "importance": 8}],
		"bonds": [{"with": "{{user}}", "bond": "{{user}}'s personal maid, devoted", "closeness": 4},
		          {"with": "Aurelia", "bond": "childhood friend", "closeness": 3}]}`}
	res, err := f.chat.TidyCard(f.ctx, f.world.ID, luna.ID)
	if err != nil {
		t.Fatal(err)
	}
	c := res.Character
	if c.Name != "Lunaria" || len(c.Bonds) != 2 || c.Bonds[0].With != "{{user}}" || c.Bonds[1].Closeness != 3 {
		t.Fatalf("tidied = %q %+v", c.Name, c.Bonds)
	}
	states, _ := f.st.States(f.ctx, f.world.ID)
	if st := states[luna.ID]; st.Closeness != 8 || st.Relation != "" {
		t.Errorf("closeness to the player = %+v", st)
	}
	events, _ := f.st.Events(f.ctx, f.world.ID)
	if len(events) != 1 || events[0].Characters[0] != "Lunaria" {
		t.Errorf("events = %+v", events)
	}

	back, err := f.chars.RestoreCard(f.ctx, luna.ID)
	if err != nil {
		t.Fatal(err)
	}
	if back.Name != "Lunaria - The Royal Maid" || len(back.Bonds) != 0 {
		t.Errorf("restored = %q %+v", back.Name, back.Bonds)
	}
}

func TestBondsAreSavedFromTheEditor(t *testing.T) {
	f := newChatFixture(t)
	c, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Mira"})
	fields := fieldsOf(c)
	fields.Bonds = []store.Bond{{With: " Odo ", Bond: "her  brother", Closeness: 9}, {With: "odo", Bond: "again"}, {With: "", Bond: "x"}}
	next, err := f.chars.Update(f.ctx, c.ID, fields)
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Bonds) != 1 || next.Bonds[0] != (store.Bond{With: "Odo", Bond: "her brother", Closeness: 5}) {
		t.Errorf("bonds = %+v", next.Bonds)
	}
}

func TestTidyCardSplitsACardOfSeveral(t *testing.T) {
	f := newChatFixture(t)
	odo, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Odo", Description: "A barkeep."})
	card, err := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{
		Name: "The Thorn Sisters", Description: "Rhea and Ivy are twin witches. Odo the barkeep owes them.",
		Scenario: "The marsh town of Fenwick.",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{
		`{"people": [{"name": "Rhea", "plays": "yes"}, {"name": "Ivy", "plays": "yes"}, {"name": "Odo", "plays": "yes"},
		  {"name": "{{user}}", "plays": "yes"}, {"name": "Captain Varo", "plays": "no"}]}`,
		`{"description": "Who: Rhea, the elder twin.", "core": "elder witch; stern",
		  "lore": [{"title": "Fenwick", "keys": ["Fenwick"], "content": "A marsh town."}],
		  "bonds": [{"with": "Ivy", "bond": "her twin sister", "closeness": 4}]}`,
		`{"description": "Who: Ivy, the younger twin.", "core": "younger witch; playful",
		  "lore": [{"title": "Fenwick", "keys": ["Fenwick"], "content": "A marsh town."}],
		  "bonds": [{"with": "Rhea", "bond": "her twin sister", "closeness": 5}]}`,
	}
	res, err := f.chat.TidyCard(f.ctx, f.world.ID, card.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Odo is already in the world: named to the twins, not made again.
	if strings.Join(res.Split, ",") != "Rhea,Ivy" || len(res.Untidied) != 0 || res.Character.ID != card.ID || res.Character.Name != "Rhea" {
		t.Fatalf("split = %v untidied %v lead %q", res.Split, res.Untidied, res.Character.Name)
	}
	if res.Lore != 1 || res.LoreBook != "From The Thorn Sisters's card" {
		t.Errorf("lore %d in %q", res.Lore, res.LoreBook)
	}
	cast, _ := f.chars.List(f.ctx, f.world.ID)
	var ivy store.Character
	n := 0
	for _, c := range cast {
		if c.Name == "Ivy" {
			ivy = c
		}
		if c.Name == "Odo" {
			n++
		}
	}
	if ivy.ID == "" || !strings.HasPrefix(ivy.Description, "Who: Ivy") || ivy.Scenario != "" || len(ivy.Bonds) != 1 || !ivy.HasOriginal || n != 1 {
		t.Fatalf("ivy = %+v, odos %d (odo %s)", ivy, n, odo.ID)
	}
	// The second tidy was told who it was for and to leave the lore alone.
	sys := f.model.requests[2]["messages"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.Contains(sys, "Reorganise only Ivy's") || !strings.Contains(sys, "Answer lore with an empty list") {
		t.Errorf("second tidy prompt:\n%s", sys)
	}
	if entries, _ := f.st.WorldLore(f.ctx, f.world.ID); len(entries) != 1 {
		t.Errorf("lore entries = %d", len(entries))
	}
}

func TestTidyCardSplitKeepsAFailedMember(t *testing.T) {
	f := newChatFixture(t)
	card, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Twins", Description: "Rhea and Ivy."})
	f.model.picks = []string{`{"people": [{"name": "Rhea", "plays": "yes"}, {"name": "Ivy", "plays": "yes"}]}`, "no", `{"description": "Who: Ivy."}`}
	res, err := f.chat.TidyCard(f.ctx, f.world.ID, card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Untidied, ",") != "Rhea" || res.Character.Name != "Rhea" || res.Character.HasOriginal {
		t.Errorf("result = %+v", res)
	}
}
