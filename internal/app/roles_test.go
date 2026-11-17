package app

import (
	"slices"
	"strings"
	"testing"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

// sceneID is the world's open scene, made when there is none.
func (f *chatFixture) sceneID(t *testing.T) string {
	t.Helper()
	v, err := f.chat.View(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	return v.SceneID
}

// newScene starts a scene at a place ("" for none) and returns its id.
func (f *chatFixture) newScene(t *testing.T, locationID string) string {
	t.Helper()
	sc, err := f.st.StartScene(f.ctx, f.world.ID, locationID)
	if err != nil {
		t.Fatal(err)
	}
	return sc.ID
}

func offersOf(f *chatFixture) []RecurringPerson {
	var out []RecurringPerson
	for _, e := range f.events {
		if r, ok := e.(RecurringPerson); ok {
			out = append(out, r)
		}
	}
	return out
}

// The innkeeper of one inn, seen over two scenes, is offered as a person to be named; adopted
// as Bram, they keep the role, remember the events that named the innkeeper there, and "the
// innkeeper" there is Bram from then on.
func TestRoleBecomesANamedCharacter(t *testing.T) {
	f := newChatFixture(t)
	f.sceneID(t)
	anchor, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Rusty Anchor", "An inn.", 0, 0)
	gull, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Salt Gull", "Another inn.", 50, 0)
	odo := f.npc(t, "Odo Brask", "")
	player, _ := f.st.Player(f.ctx, f.world.ID)
	cast := []store.Character{odo}

	innkeeper := prompt.Extraction{
		NewPeople: []prompt.Mention{{Kind: prompt.MentionRole, Role: "innkeeper", Note: "pours ale"},
			{Kind: prompt.MentionGroup, Name: "bandits", Note: "on the road"}},
		Events: []prompt.ExtractedEvent{{Text: "The innkeeper poured ale.", Characters: []string{"the innkeeper", "Odo Brask"}}},
	}
	s1 := f.newScene(t, anchor.ID)
	at := windowAt{SceneID: s1, Place: place{anchor.ID, anchor.Name}, MsgID: "m1"}
	f.chat.notePeople(f.ctx, f.world.ID, innkeeper, cast, at)
	at.MsgID = "m2"
	f.chat.notePeople(f.ctx, f.world.ID, innkeeper, cast, at)
	// The Salt Gull's innkeeper is somebody else.
	f.chat.notePeople(f.ctx, f.world.ID, innkeeper, cast, windowAt{SceneID: s1, Place: place{gull.ID, gull.Name}, MsgID: "m3"})

	ideas, _ := f.chars.Ideas(f.ctx, f.world.ID)
	if slices.ContainsFunc(ideas, func(i Idea) bool { return i.Kind == "person" }) {
		t.Fatalf("a role seen in one scene is an idea: %+v", ideas)
	}
	if len(offersOf(f)) != 0 {
		t.Fatal("offered after one scene")
	}
	s2 := f.newScene(t, anchor.ID)
	f.chat.notePeople(f.ctx, f.world.ID, innkeeper, cast, windowAt{SceneID: s2, Place: place{anchor.ID, anchor.Name}, MsgID: "m4"})
	offers := offersOf(f)
	if len(offers) != 1 || offers[0].Name != "" || offers[0].Role != "innkeeper" || offers[0].Place != "Rusty Anchor" {
		t.Fatalf("offers = %+v", offers)
	}
	sugg, _ := f.st.Suggestions(f.ctx, f.world.ID)
	var bandits store.Suggestion
	for _, g := range sugg {
		if g.Kind == prompt.MentionGroup {
			bandits = g
		}
	}
	if len(sugg) != 3 || bandits.Name != "bandits" || bandits.Scenes != 2 {
		t.Fatalf("suggestions (two innkeepers, the bandits as a group) = %+v", sugg)
	}
	// The Memory screen shows the bandits (two scenes) and the Anchor's innkeeper, not the
	// Gull's (one scene); the bandits go into the lore, keyed in both numbers.
	mem := NewMemoryService(f.chat)
	mv, err := mem.View(f.ctx, f.world.ID)
	if err != nil || len(mv.Suggestions) != 2 {
		t.Fatalf("memory suggestions = %+v %v", mv.Suggestions, err)
	}
	if _, err := mem.AddSuggestedLore(f.ctx, f.world.ID, bandits.ID, "From the story"); err != nil {
		t.Fatal(err)
	}
	lore, _ := f.st.WorldLore(f.ctx, f.world.ID)
	if len(lore) != 1 || lore[0].Title != "Bandits" || strings.Join(lore[0].Keys, ",") != "bandits,bandit" || lore[0].Content != "on the road" {
		t.Fatalf("lore = %+v", lore)
	}
	// Once in the lore, the bandit is never suggested again.
	f.chat.notePeople(f.ctx, f.world.ID, prompt.Extraction{NewPeople: []prompt.Mention{{Kind: prompt.MentionGroup, Name: "the Bandit"}}},
		cast, windowAt{SceneID: s2, Place: place{anchor.ID, anchor.Name}, MsgID: "m4b"})
	for _, g := range mustSuggestions(t, f) {
		if g.Kind == prompt.MentionGroup {
			t.Errorf("suggested again: %+v", g)
		}
	}
	ideas, _ = f.chars.Ideas(f.ctx, f.world.ID)
	if len(ideas) == 0 || ideas[0].Kind != "person" || ideas[0].Role != "innkeeper" || ideas[0].Place != "Rusty Anchor" || ideas[0].Scenes != 2 {
		t.Fatalf("ideas = %+v", ideas)
	}

	// Memory that names the innkeeper at the Anchor, and one at the Gull.
	if _, err := f.st.SaveWindow(f.ctx, f.world.ID, "", s2, 1, 2, []store.NewEvent{
		{SceneID: s2, LocationID: anchor.ID, Text: "The innkeeper warned Aria about the tax men.", Characters: []string{"the innkeeper"},
			Origin: store.OriginChat, Witnesses: []string{player.ID}, Importance: 5},
		{SceneID: s2, LocationID: gull.ID, Text: "The other innkeeper shrugged.", Characters: []string{"Innkeeper"},
			Origin: store.OriginChat, Witnesses: []string{player.ID}, Importance: 3},
	}); err != nil {
		t.Fatal(err)
	}

	// Drafting invents a name and keeps the role with its place.
	f.model.picks = []string{`{"name": "Bram Holt", "description": "A stout innkeeper.", "personality": "gruff, kind", "core": "innkeeper of the Rusty Anchor; gruff", "examples": ["\"Ale?\""]}`}
	draft, err := f.chat.DraftSuggested(f.ctx, f.world.ID, ideas[0].SuggestionID)
	if err != nil {
		t.Fatal(err)
	}
	if draft.Name != "Bram Holt" || draft.Role != "innkeeper · Rusty Anchor" {
		t.Fatalf("draft = %+v", draft)
	}
	if body := strings.ToLower(f.model.lastPrompt()); !strings.Contains(body, `calls "innkeeper", at rusty anchor`) ||
		!strings.Contains(body, "tax men") || strings.Contains(body, "shrugged") {
		t.Errorf("draft prompt lacks the role, place or what the player saw:\n%s", f.model.lastPrompt())
	}
	f.newScene(t, gull.ID) // adopted while the scene is elsewhere, they are placed at the Anchor
	bram, err := f.chat.AdoptSuggested(f.ctx, f.world.ID, ideas[0].SuggestionID, draft, false)
	if err != nil {
		t.Fatal(err)
	}
	if bram.Role != "innkeeper · Rusty Anchor" || bram.LocationID != anchor.ID {
		t.Errorf("adopted = %+v", bram)
	}
	evs, _ := f.st.Events(f.ctx, f.world.ID)
	for _, e := range evs {
		saw := slices.Contains(e.Witnesses, bram.ID)
		if saw != strings.Contains(e.Text, "tax men") {
			t.Errorf("Bram witnessed %q: %v", e.Text, saw)
		}
	}

	// From now on the Anchor's innkeeper is Bram: not suggested again, and named in extraction.
	cast, _ = f.st.Characters(f.ctx, f.world.ID)
	f.events = nil
	f.chat.notePeople(f.ctx, f.world.ID, innkeeper, cast, windowAt{SceneID: s2, Place: place{anchor.ID, anchor.Name}, MsgID: "m5"})
	open, _ := f.st.Suggestions(f.ctx, f.world.ID)
	for _, g := range open {
		if g.LocationID == anchor.ID {
			t.Errorf("the Anchor's innkeeper suggested again: %+v", g)
		}
	}
	if c, ok := whoIs(cast, "the innkeeper", place{anchor.ID, anchor.Name}); !ok || c.ID != bram.ID {
		t.Errorf("the innkeeper at the Anchor = %+v %v", c, ok)
	}
	if _, ok := whoIs(cast, "the innkeeper", place{gull.ID, gull.Name}); ok {
		t.Error("the Gull's innkeeper is Bram")
	}
	if got := knownRoles(cast, place{anchor.ID, anchor.Name}); len(got) != 1 || got[0].Name != "Bram Holt" {
		t.Errorf("known roles = %+v", got)
	}
	if q := withRoles("Bram, any news?", cast); !strings.HasPrefix(q, "innkeeper ") {
		t.Errorf("recall query = %q", q)
	}
	if core := prompt.CoreOf(toPromptChar(bram), func(s string) string { return s }); !strings.HasPrefix(core, "innkeeper of the Rusty Anchor") {
		t.Errorf("core = %q", core)
	}
}

// A role-only suggestion becomes the named person once the story names them at that place.
func TestNamingARoleTakesItsSuggestion(t *testing.T) {
	f := newChatFixture(t)
	f.sceneID(t)
	anchor, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Rusty Anchor", "", 0, 0)
	s1 := f.newScene(t, anchor.ID)
	at := windowAt{SceneID: s1, Place: place{anchor.ID, anchor.Name}, MsgID: "m1"}
	f.chat.notePeople(f.ctx, f.world.ID, prompt.Extraction{NewPeople: []prompt.Mention{{Kind: prompt.MentionRole, Role: "innkeeper"}}}, nil, at)
	s2 := f.newScene(t, anchor.ID)
	at = windowAt{SceneID: s2, Place: place{anchor.ID, anchor.Name}, MsgID: "m2"}
	f.chat.notePeople(f.ctx, f.world.ID, prompt.Extraction{NewPeople: []prompt.Mention{{Kind: prompt.MentionPerson, Name: "Bram", Role: "innkeeper"}}}, nil, at)
	sugg, _ := f.st.Suggestions(f.ctx, f.world.ID)
	if len(sugg) != 1 || sugg[0].Name != "Bram" || sugg[0].Scenes != 2 || sugg[0].Mentions != 2 {
		t.Fatalf("suggestions = %+v", sugg)
	}
	if o := offersOf(f); len(o) != 1 || o[0].Name != "Bram" {
		t.Errorf("offers = %+v", o)
	}
}

// The player is never known by a role.
func TestThePlayerHasNoRole(t *testing.T) {
	f := newChatFixture(t)
	f.sceneID(t)
	p, _ := f.st.Player(f.ctx, f.world.ID)
	fields := fieldsOf(p)
	fields.Role = "captain"
	got, err := f.chars.Update(f.ctx, p.ID, fields)
	if err != nil || got.Role != "" {
		t.Errorf("player = %+v %v", got, err)
	}
}

func mustSuggestions(t *testing.T, f *chatFixture) []store.Suggestion {
	t.Helper()
	gs, err := f.st.Suggestions(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	return gs
}

// Who mattered comes first: a fence who betrayed the player once outranks a fisher who was
// talked about all evening.
func TestIdeasRankByImpact(t *testing.T) {
	f := newChatFixture(t)
	scene := f.sceneID(t)
	player, _ := f.st.Player(f.ctx, f.world.ID)
	for i, name := range []string{"Sal", "Sal", "Sal", "Vex"} {
		if _, err := f.st.MentionPerson(f.ctx, store.PersonMention{WorldID: f.world.ID, Name: name, SceneID: scene,
			MessageID: "m" + string(rune('0'+i)), Create: true}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.st.SaveWindow(f.ctx, f.world.ID, "", scene, 1, 8, []store.NewEvent{
		{SceneID: scene, Text: "Sal mended a net.", Characters: []string{"Sal"}, Importance: 1, Origin: store.OriginChat, Witnesses: []string{player.ID}},
		{SceneID: scene, Text: "Sal talked about the weather.", Characters: []string{"Sal"}, Importance: 1, Origin: store.OriginChat, Witnesses: []string{player.ID}},
		{SceneID: scene, Text: "Vex sold Aria out to the watch.", Characters: []string{"Aria"}, Importance: 9, Origin: store.OriginChat, Witnesses: []string{player.ID}},
	}); err != nil {
		t.Fatal(err)
	}
	ideas, err := f.chars.Ideas(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ideas) < 2 || ideas[0].Name != "Vex" || ideas[1].Name != "Sal" {
		t.Errorf("ideas = %+v", ideas)
	}
}
