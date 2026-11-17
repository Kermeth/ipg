package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

// TestLiveNamedRoles plays three short scenes at an inn whose keeper the story never names,
// with bandits, a siren and a named stranger in the talk, and extracts each for real. It
// checks that groups and creatures are not suggested, that the innkeeper is one role-only
// suggestion counted in scenes, that drafting names them, and that after adoption the
// innkeeper is the new character, never suggested again.
func TestLiveNamedRoles(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{}, false)
	ctx, c, wid := r.ctx, r.chat, r.w.ID
	anchor, _ := r.st.CreateLocation(ctx, wid, "Rusty Anchor", "A low inn by the fish market, smelling of tar and stew.", 300, 0)
	market, _ := r.st.CreateLocation(ctx, wid, "Fish Market", "Stalls of the morning catch.", 320, 40)

	scene := func(at store.Location) {
		t.Helper()
		sc, err := r.st.StartScene(ctx, wid, at.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := joinScene(ctx, r.st, wid, sc, r.aria.ID); err != nil {
			t.Fatal(err)
		}
	}
	player := func(s string) { r.say(t, store.RolePlayer, "Aria", r.aria.ID, s) }
	narr := func(s string) { r.say(t, store.RoleNarrator, "Narrator", "", s) }
	extract := func(label string) {
		t.Helper()
		start := time.Now()
		for {
			more, err := c.extractNext(ctx, wid, true)
			if err != nil {
				t.Fatalf("%s: extract: %v", label, err)
			}
			if !more {
				break
			}
		}
		t.Logf("%s: extracted in %s", label, time.Since(start).Round(time.Millisecond))
		evs, _ := r.st.Events(ctx, wid)
		for _, e := range evs {
			t.Logf("  event %q characters=%v", e.Text, e.Characters)
		}
		gs, _ := r.st.Suggestions(ctx, wid)
		for _, g := range gs {
			t.Logf("  suggestion kind=%s name=%q role=%q at=%s mentions=%d scenes=%d nudged=%v note=%q",
				g.Kind, g.Name, g.Role, g.LocationID, g.Mentions, g.Scenes, g.Nudged, g.Note)
		}
	}
	innkeeperAt := func() (store.Suggestion, bool) {
		gs, _ := r.st.Suggestions(ctx, wid)
		for _, g := range gs {
			if roleOnly(g) && g.LocationID == anchor.ID && prompt.SameRole(g.Role, "innkeeper") {
				return g, true
			}
		}
		return store.Suggestion{}, false
	}
	noGroups := func(label string) {
		t.Helper()
		gs, _ := r.st.Suggestions(ctx, wid)
		for _, g := range gs {
			n := strings.ToLower(g.Name + " " + g.Role)
			for _, bad := range []string{"bandit", "siren", "fishermen", "sailors", "guards"} {
				if g.Kind == "person" && strings.Contains(n, bad) {
					t.Errorf("%s: a group or creature suggested as a person: %+v", label, g)
				}
			}
		}
	}

	// Scene 1: the innkeeper, bandits, a siren, and Sela, who has a name.
	scene(anchor)
	player("*I shake the rain off my cloak and sit at the bar of the Rusty Anchor.* Something hot, please.")
	narr("The innkeeper, a broad man with flour on his forearms, slides a bowl of fish stew across the bar. \"Eat while it's hot. You came up the north road? Bandits have been taking carts there all month.\"")
	player("I did. Saw a burned wagon by the ford. Who's behind it?")
	narr("The innkeeper lowers his voice. \"Nobody knows. And the fishermen won't sail past the point after dark either. They swear a siren sings out there and drags men under.\"")
	player("A siren. *I laugh.* You believe that?")
	narr("A sharp-tongued fishwife at the next table cuts in. \"Laugh all you like. My man heard her. I'm Sela, and I don't lie.\" The innkeeper shrugs and refills Aria's cup.")
	player("*I raise my cup to Sela.* Then I'll keep away from the point.")
	narr("The innkeeper wipes the bar and tells Aria a room upstairs costs three copper, breakfast included.")
	extract("scene 1")
	noGroups("scene 1")
	if g, ok := innkeeperAt(); !ok {
		t.Errorf("scene 1: no role-only innkeeper at the Rusty Anchor")
	} else if g.Scenes != 1 || g.Nudged {
		t.Errorf("scene 1: innkeeper = %+v", g)
	}

	// Scene 2: the next morning, the innkeeper again.
	scene(anchor)
	player("*I come down for breakfast.* Morning. Any news from the road?")
	narr("The innkeeper sets down bread and smoked herring. \"A caravan master came in at dawn. Lost two wagons to the same bandits. He's offering coin to anyone who rides guard.\"")
	player("Where do I find him?")
	narr("\"Fish market, by the ice house,\" the innkeeper says, tapping the bar. \"Tell him the Anchor sent you. And pay me for the room first.\"")
	player("*I count out three copper.* Fair enough.")
	narr("The innkeeper pockets the coins with a grunt of thanks and goes back to his kettle.")
	extract("scene 2")
	noGroups("scene 2")
	g, ok := innkeeperAt()
	if !ok {
		t.Fatalf("scene 2: no role-only innkeeper at the Rusty Anchor")
	}
	if g.Scenes != 2 || !g.Nudged {
		t.Errorf("scene 2: innkeeper not counted in two scenes and offered: %+v", g)
	}

	// Drafting names them.
	start := time.Now()
	draft, err := c.DraftSuggested(ctx, wid, g.ID)
	if err != nil {
		t.Fatalf("draft: %v", err)
	}
	b, _ := json.MarshalIndent(draft, "", " ")
	t.Logf("draft in %s: %s", time.Since(start).Round(time.Millisecond), b)
	if n := strings.ToLower(draft.Name); n == "" || strings.Contains(n, "innkeeper") {
		t.Errorf("draft name = %q", draft.Name)
	}
	if !strings.Contains(draft.Role, "innkeeper") {
		t.Errorf("draft role = %q", draft.Role)
	}
	// Adopted while the scene is elsewhere, they stay at the inn.
	scene(market)
	keeper, err := c.AdoptSuggested(ctx, wid, g.ID, draft, false)
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	evs, _ := r.st.Events(ctx, wid)
	saw := 0
	for _, e := range evs {
		for _, w := range e.Witnesses {
			if w == keeper.ID {
				saw++
			}
		}
	}
	t.Logf("adopted %s (%s) at %s, witness of %d events", keeper.Name, keeper.Role, keeper.LocationID, saw)
	if saw == 0 {
		t.Errorf("the adopted innkeeper remembers nothing")
	}

	// Scene 3: back at the inn, the story still says "the innkeeper".
	scene(anchor)
	player("*I come back at dusk, mud to the knees.* The caravan master hired me. Stew?")
	narr("The innkeeper grins and ladles a bowl. \"Told you he'd pay. Sit, you look half drowned.\"")
	player("Any word on the bandits?")
	narr("\"Only that they've moved south of the ford,\" the innkeeper says. \"Mind yourself out there.\"")
	extract("scene 3")
	if g, ok := innkeeperAt(); ok {
		t.Errorf("scene 3: the innkeeper suggested again: %+v", g)
	}
	evs, _ = r.st.Events(ctx, wid)
	named := 0
	for _, e := range evs {
		if e.SceneID == "" {
			continue
		}
		for _, n := range e.Characters {
			if prompt.SameName(n, keeper.Name) {
				named++
			}
		}
	}
	t.Logf("events naming %s: %d", keeper.Name, named)
	if named == 0 {
		t.Logf("  note: scene 3's events still call them the innkeeper (recall bridges it through the role)")
	}
}
