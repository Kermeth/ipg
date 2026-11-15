package slop

import (
	"slices"
	"testing"
)

func phrases(rs []Repeat) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Phrase)
	}
	return out
}

func TestRepeatsFindsPhraseAcrossReplies(t *testing.T) {
	got := phrases(Repeats([]string{
		"*A shiver runs down her spine as the door creaks.*",
		"\"Stay,\" she says. *A shiver runs down her spine again.*",
	}, nil))
	if !slices.Contains(got, "a shiver runs down her spine") {
		t.Fatalf("want the longest phrase, got %q", got)
	}
	// Its parts are not reported apart.
	for _, p := range got {
		if p == "shiver runs down her" || p == "runs down her spine" {
			t.Fatalf("sub-phrase %q reported beside the whole: %q", p, got)
		}
	}
}

func TestRepeatsNeedsTwoReplies(t *testing.T) {
	got := Repeats([]string{"her eyes sparkle with mischief, her eyes sparkle with mischief"}, nil)
	if len(got) != 0 {
		t.Fatalf("a phrase repeated inside one reply is not a stock phrase: %v", got)
	}
}

func TestRepeatsSkipsNamesAndProperNouns(t *testing.T) {
	got := phrases(Repeats([]string{
		"Mira smiles at the old harbour wall. They walk toward Saltmere Docks slowly.",
		"Mira smiles at the old harbour wall. They walk toward Saltmere Docks slowly.",
	}, []string{"Mira"}))
	for _, p := range got {
		for _, bad := range []string{"Mira", "mira", "Saltmere", "Docks"} {
			if containsWords(p, bad) {
				t.Fatalf("%q holds a name: %q", p, got)
			}
		}
	}
	if !slices.Contains(got, "smiles at the old harbour wall") {
		t.Fatalf("the rest should still count: %q", got)
	}
}

func TestRepeatsStopWordsAlone(t *testing.T) {
	got := Repeats([]string{"and then she was there with him", "and then she was there with him"}, nil)
	if len(got) != 0 {
		t.Fatalf("function words alone are grammar: %v", got)
	}
}

func TestRepeatsDoesNotCrossPunctuation(t *testing.T) {
	got := phrases(Repeats([]string{
		"The rain falls. Heavy boots echo nearby.",
		"The rain falls. Heavy boots echo nearby.",
	}, nil))
	for _, p := range got {
		if containsWords(p, "falls heavy") {
			t.Fatalf("crossed a sentence: %q", got)
		}
	}
}

func TestRepeatsSkipsRollLines(t *testing.T) {
	got := Repeats([]string{
		"[🎲 Mira tries to pick the heavy iron lock: 7, mixed]",
		"[🎲 Mira tries to pick the heavy iron lock: 9, hit]",
	}, nil)
	if len(got) != 0 {
		t.Fatalf("roll lines are the app's, not the model's: %v", got)
	}
}

func TestRepeatsWindow(t *testing.T) {
	replies := []string{"a pleasant warm breeze drifts in", "a pleasant warm breeze drifts in"}
	for range Window {
		replies = append(replies, "nothing at all")
	}
	if got := Repeats(replies, nil); len(got) != 0 {
		t.Fatalf("repeats older than the window decay: %v", got)
	}
}

func TestRepeatsOneLongSentenceIsOnePhrase(t *testing.T) {
	got := phrases(Repeats([]string{
		"a mix of fear and longing fills her",
		"a mix of fear and longing fills her",
	}, nil))
	if len(got) != 1 {
		t.Fatalf("a repeated sentence should give one phrase, not its overlapping chain: %q", got)
	}
}

func TestRepeatsShorterWinsWhenItRecursMore(t *testing.T) {
	got := phrases(Repeats([]string{
		"her breath hitches softly as the candle gutters",
		"her breath hitches softly as the candle gutters",
		"then her breath hitches softly again",
	}, nil))
	if len(got) == 0 || got[0] != "her breath hitches softly" {
		t.Fatalf("the phrase in all three replies should come first: %q", got)
	}
}

func TestRepeatsLowersSentenceStart(t *testing.T) {
	got := phrases(Repeats([]string{
		"Heat pools low in her belly.",
		"She sighs. Heat pools low in her belly.",
	}, nil))
	if !slices.Contains(got, "heat pools low in her belly") {
		t.Fatalf("got %q", got)
	}
}

func TestRepeatsHyphenatedWord(t *testing.T) {
	got := phrases(Repeats([]string{
		"she looks up with half-lidded eyes and smiles",
		"he meets her half-lidded eyes and smiles",
	}, nil))
	if !slices.Contains(got, "half-lidded eyes and smiles") {
		t.Fatalf("got %q", got)
	}
}

func TestRepeatsCapped(t *testing.T) {
	var a []string
	for _, w := range []string{"red", "blue", "green", "gold", "grey", "pale", "dark", "warm", "cold", "soft",
		"hard", "wild", "calm", "bold", "deep", "thin", "wide", "slow", "fast", "loud", "dull", "keen", "rich", "poor", "true", "pure"} {
		a = append(a, w+" lanterns swing overhead.")
	}
	r := []string{}
	for range 2 {
		r = append(r, joinLines(a))
	}
	if got := Repeats(r, nil); len(got) > MaxAuto {
		t.Fatalf("%d phrases, cap %d", len(got), MaxAuto)
	}
}

func joinLines(s []string) string {
	out := ""
	for _, x := range s {
		out += x + "\n"
	}
	return out
}

func TestDefaultsAreMultiWordOrClassic(t *testing.T) {
	for _, d := range Defaults {
		if len(words(d)) < 2 && d != "ministrations" {
			t.Errorf("single-word default %q bans an ordinary word everywhere", d)
		}
	}
}
