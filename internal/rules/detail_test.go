package rules

import (
	"encoding/json"
	"testing"
)

// The claim in Readout's own comment — "the UI builds its own version from Result.Modifiers
// using Label" — was untrue for eight milestones, because nothing but the finished string
// ever left the engine. This is the shape that makes it true, so it is worth pinning that
// everything the sentence contains is separately reachable.
func TestDescribeCarriesTheWholeArithmetic(t *testing.T) {
	res := Result{
		Outcome: Outcome{Dice: [2]int{3, 4}, Net: 1, Total: 8, Band: Partial},
		Modifiers: []Modifier{
			{Source: SourceActorTag, Slug: "sword-training", Label: "sword training", Value: 1},
			{Source: SourceTargetTag, Slug: "armoured", Label: "armoured", Value: -1},
			{Source: SourceDisposition, Slug: "disposition", Label: "disposition", Value: 1},
		},
	}

	d := Describe(KindAttack, "", "Sera Vane", res)
	if d.Kind != KindAttack || d.Target != "Sera Vane" {
		t.Errorf("kind/target lost: %q / %q", d.Kind, d.Target)
	}
	if d.Dice != [2]int{3, 4} || d.Net != 1 || d.Total != 8 {
		t.Errorf("numbers lost: %+v", d)
	}
	// The name, not the int. A 1 in a stored blob means nothing to whoever reads it back.
	if d.Band != "PARTIAL" {
		t.Errorf("band %q, want PARTIAL", d.Band)
	}
	if d.PartialFrom != 7 || d.FullFrom != 10 {
		t.Errorf("thresholds %d/%d, want 7/10", d.PartialFrom, d.FullFrom)
	}
	if len(d.Modifiers) != 3 {
		t.Fatalf("modifiers %d, want 3", len(d.Modifiers))
	}

	// The one thing the readout string could never say: which of these came from the other
	// side of the fight and therefore had its sign flipped on the way in.
	inverted := 0
	for _, m := range d.Modifiers {
		if m.Inverted() {
			inverted++
			if m.Slug != "armoured" {
				t.Errorf("%q reported as inverted", m.Slug)
			}
		}
	}
	if inverted != 1 {
		t.Errorf("%d inverted modifiers, want 1", inverted)
	}
}

// It is persisted as JSON on the turn and emitted as JSON to the screen, so a field that does
// not survive a round trip is a field that does not exist as far as either reader is
// concerned.
func TestDetailSurvivesJSON(t *testing.T) {
	want := Describe(KindPersuade, "Seraphina", "Old Marrin", Result{
		Outcome:   Outcome{Dice: [2]int{6, 5}, Net: -1, Total: 10, Band: Full},
		Modifiers: []Modifier{{Source: SourceStanding, Slug: "standing", Label: "standing", Value: -1}},
	})

	encoded, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got Detail
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Kind != want.Kind || got.Target != want.Target || got.Band != want.Band ||
		got.Dice != want.Dice || got.Net != want.Net || got.Total != want.Total ||
		got.PartialFrom != want.PartialFrom || got.FullFrom != want.FullFrom ||
		len(got.Modifiers) != 1 || got.Modifiers[0] != want.Modifiers[0] {
		t.Errorf("round trip lost something:\n got %+v\nwant %+v", got, want)
	}
}

// Nil slices cross the Go/JS boundary as null, and every call site on the other side then has
// to remember `?? []`. A roll with no modifiers is the ordinary case for an unmarked
// character, not an edge one.
func TestARollWithNoModifiersCrossesAsAnEmptyList(t *testing.T) {
	encoded, err := json.Marshal(Describe(KindOther, "", "", Result{Outcome: Outcome{Total: 7, Band: Partial}}))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &raw); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if string(raw["modifiers"]) != "[]" {
		t.Errorf("modifiers encoded as %s, want []", raw["modifiers"])
	}
}
