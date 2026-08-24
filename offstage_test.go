package main

import (
	"testing"

	"ipg/internal/store"
)

// The reported defect, as a unit: a character the campaign holds but this scene does not must
// not be reachable by anything an agent answers.
//
// The player mentioned the guard they had stolen a map from several scenes earlier. Three
// things conspired. The router's "Characters present" list was store.NPCs — the whole cast —
// so the guard was a name it could route to; the referee's "Others present" list was the same
// query, so the guard was a target it could pick; and walkOn deduplicates by name, so even
// answering with the bare word "guard" found the existing row and handed it back. The engine
// then rolled a perfectly correct check against somebody two districts away.
func TestOffstageCharactersAreNotInTheRoom(t *testing.T) {
	cast := []store.Character{
		{ID: "n1", Name: "Torvin"},
		{ID: "n2", Name: "Sera Vane"},
		{ID: "n3", Name: "The Gate Guard"},
	}
	turns := []store.Turn{
		{Role: store.RoleNarrator, Content: "Sera Vane is waiting by the door."},
		{Role: store.RoleNPC, Speaker: "Torvin", Content: `"You are late."`},
	}

	present := presentAmong(cast, turns, nil, RailLimit)
	if len(present) != 2 {
		t.Fatalf("present = %v, want Torvin and Sera Vane", castNames(present))
	}

	// Article-insensitive, matching walkOn's own deduplication: the referee answers with
	// whatever the player wrote, and the player wrote "the guard".
	for _, name := range []string{"The Gate Guard", "the gate guard", "Gate Guard"} {
		if !offstage(cast, present, name) {
			t.Errorf("offstage(%q) = false: a guard nobody in this scene has mentioned reads as present", name)
		}
	}

	// Everyone this scene has actually been about is still reachable. This is the half that
	// matters most: narrowing the list must not cost an NPC their first wound, which is the
	// defect that made resolveCheck offer the cast rather than the tag owners in the first
	// place.
	for _, name := range []string{"Torvin", "Sera Vane", "sera vane"} {
		if offstage(cast, present, name) {
			t.Errorf("offstage(%q) = true: somebody in the scene was ruled out of it", name)
		}
	}

	// Somebody the cast has never held is NOT offstage — they are a walk-on the Narrator has
	// just introduced, and refusing them would put the blow back on nobody at all.
	for _, name := range []string{"A Bandit", "Innkeeper", ""} {
		if offstage(cast, present, name) {
			t.Errorf("offstage(%q) = true: a name nobody holds is a new character, not an absent one", name)
		}
	}
}

// Presence is read from the scene's own turns, so a name that appears ONLY in the line the
// player has just typed does not put that person in the room. buildInput runs before the
// player's turn is appended, which is what makes this hold on the live path — a mention is a
// mention until the scene says otherwise.
func TestAMentionDoesNotMakeSomebodyPresent(t *testing.T) {
	cast := []store.Character{{ID: "n1", Name: "Torvin"}, {ID: "n2", Name: "The Gate Guard"}}
	turns := []store.Turn{{Role: store.RoleNPC, Speaker: "Torvin", Content: `"Sit down."`}}

	present := presentAmong(cast, turns, nil, RailLimit)
	if !offstage(cast, present, "The Gate Guard") {
		t.Errorf("present = %v: the guard is in the room on the strength of being talked about",
			castNames(present))
	}
}

func castNames(cs []store.Character) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Name)
	}
	return out
}
