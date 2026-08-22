package memory

import (
	"strings"
	"testing"
)

// The block is spoken ABOUT people, not TO them, and the player is named in every line.
// "you distrust them" is right in a digest handed to the person doing the distrusting and
// wrong here, where three people are in the sentence and "you" is already the Narrator.
func TestPressuresAreWrittenFromOutsideAndNameThePlayer(t *testing.T) {
	got := Pressures([]Pressure{
		{Name: "Sera Vane", Wants: "the ledger back.", NextStep: "lean on the harbour clerk", Disposition: -2},
	}, "Kess")

	want := "Sera Vane — wants the ledger back; next: lean on the harbour clerk; distrusts Kess."
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if strings.Contains(got, "you") {
		t.Errorf("second person leaked into a third-person block: %q", got)
	}
}

// A blocked goal is the most useful thing in the block — a character who is not getting what
// they want is a character about to try something else — but "blocked" is a field name, not
// a thing to narrate.
func TestABlockedWantSaysSoInWords(t *testing.T) {
	got := Pressures([]Pressure{
		{Name: "Torvin", Wants: "his forge back", Blocked: true},
	}, "Kess")

	if !strings.Contains(got, "is not getting it") {
		t.Errorf("blocked goal not spelled out: %q", got)
	}
	if strings.Contains(strings.ToLower(got), "blocked") {
		t.Errorf("the status word reached the prompt: %q", got)
	}
}

// Neutral is nothing to spend, and a line of prompt that says so is a line wasted. A
// character with no want and no feeling is skipped entirely: "Old Marrin —" invites the model
// to invent the motive it was not given.
func TestNothingToWantIsNoLineAtAll(t *testing.T) {
	got := Pressures([]Pressure{
		{Name: "Old Marrin", Disposition: 0},
		{Name: "Sera", Wants: "quiet", Disposition: 0},
		{Name: "", Wants: "everything"},
	}, "Kess")

	if strings.Contains(got, "Old Marrin") {
		t.Errorf("empty character rendered: %q", got)
	}
	if strings.Contains(got, "no strong feeling") {
		t.Errorf("neutral disposition rendered: %q", got)
	}
	if got != "Sera — wants quiet." {
		t.Errorf("got %q", got)
	}
}

// The digest and the pressure block must never disagree about what a number means, which is
// why they share dispositionBand rather than each carrying thresholds.
func TestBothRenderingsShareTheSameBands(t *testing.T) {
	feeling := map[dispBand]string{
		bandHates: "hate", bandDistrusts: "distrust", bandWary: "wary",
		bandNeutral: "", bandWarm: "warm", bandTrusts: "trust", bandDevoted: "devoted",
	}

	for v := -4; v <= 4; v++ {
		band := dispositionBand(v)
		second, third := dispositionWord(v), dispositionToward(v, "Kess")

		if band == bandNeutral {
			if third != "" {
				t.Errorf("disposition %d is neutral but rendered %q", v, third)
			}
			continue
		}
		word := feeling[band]
		if !strings.Contains(second, word) || !strings.Contains(third, word) {
			t.Errorf("disposition %d: %q and %q do not both describe %q", v, second, third, word)
		}
	}
}

func TestPressuresAreEmptyWhenNobodyIsThere(t *testing.T) {
	if got := Pressures(nil, "Kess"); got != "" {
		t.Errorf("got %q, want empty", got)
	}
}
