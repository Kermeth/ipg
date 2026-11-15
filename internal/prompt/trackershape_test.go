package prompt

import (
	"strings"
	"testing"
)

// Without a grammar the keys are known only from the prompt: Shape spells them out with the
// pass's own names. KoboldCpp enforces the grammar, so its prompt must not change.
func TestTrackerShapeOnlyWhenAsked(t *testing.T) {
	in := TrackerInput{
		PlayerName: "Aria",
		Present:    []TrackedChar{{Name: "Aria", IsPlayer: true}, {Name: "Odo"}},
		Absent:     []string{"Mira"},
		Kinds:      TrackerKinds{Time: true, Wardrobe: true, Relations: true, Presence: true, Threads: true},
		Rumours:    []ThreadRef{{ID: "x", Text: "The temple is hiring"}},
		New:        []Line{{Name: "Aria", Role: LinePlayer, Content: "Hello."}},
	}
	plain, grammar := BuildTracker(in)
	if strings.Contains(plain[0].Content, "exactly this shape") {
		t.Error("the shape is in the prompt without Shape")
	}
	in.Shape = true
	shaped, grammar2 := BuildTracker(in)
	sys := shaped[0].Content
	for _, want := range []string{`"name": "Odo"`, "Aria, Odo, Mira", `"heard": [{"id": "S1"`, `"closeness": 0`} {
		if !strings.Contains(sys, want) {
			t.Errorf("shape lacks %q:\n%s", want, sys)
		}
	}
	if !strings.HasPrefix(sys, plain[0].Content) || shaped[1].Content != plain[1].Content || grammar != grammar2 {
		t.Error("Shape changed more than adding the shape at the end of the rules")
	}
	in.Kinds.Threads = false
	if noThreads, _ := BuildTracker(in); strings.Contains(noThreads[0].Content, `"threads"`) {
		t.Error("the shape names threads with threads off")
	}
}
