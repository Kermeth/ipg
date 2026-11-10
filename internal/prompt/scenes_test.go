package prompt

import (
	"strings"
	"testing"
)

func sceneInput() SceneCardsInput {
	return SceneCardsInput{
		WorldName: "Aden", PlayerName: "Kael", Hint: "a week later", Now: "Day 1, 20:00 (evening)", Clock: 20 * 60, Here: "Giran",
		Places: []ScenePlace{{Name: "Dion", Minutes: 120}, {Name: "Giran", Minutes: 0}, {Name: "Gludio", Minutes: -1}},
		Cast: []OpeningChar{
			{Name: "Rin", Core: "a sharp-tongued mage", Where: "here"},
			{Name: "Alise", Core: "a scarred knight", Where: "here"},
			{Name: "Mira", Where: "Dion"},
		},
		Threads: []string{"a blacksmith's furnace burns with blue fire"},
		Recent:  []string{"Rin: \"Move it.\"", "Narrator: The forge door glows."},
	}
}

func TestSceneCardsPromptCarriesTheStory(t *testing.T) {
	msgs, grammar := BuildSceneCards(sceneInput())
	all := msgs[0].Content + msgs[1].Content
	for _, want := range []string{"follow", "character", "complication", "a week later", "Giran (here)",
		"Dion (120 minutes away)", "Rin (a sharp-tongued mage), here now", "Mira, at Dion", "blue fire", "The forge door glows"} {
		if !strings.Contains(all, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	for _, want := range []string{`"\"Giran\""`, `"\"Rin\""`, `card "," ws card "," ws card`} {
		if !strings.Contains(grammar, want) {
			t.Errorf("grammar lacks %s:\n%s", want, grammar)
		}
	}
	// Here comes first among the places.
	if strings.Index(grammar, `"\"Giran\""`) > strings.Index(grammar, `"\"Dion\""`) {
		t.Error("here is not the first place")
	}
}

func TestParseSceneCardsKeepsOnlyWhatTheWorldHas(t *testing.T) {
	in := sceneInput()
	answer := `{"cards": [
	 {"emoji": "🌅", "title": "**The Morning After**", "pitch": "Dawn over the harbour.", "place": "giran", "hours": 9, "with": ["Rin", "rin", "Nobody"]},
	 {"emoji": "Rin", "title": "Old Scars", "pitch": "Alise sharpens her sword by the fire.", "place": "Atlantis", "hours": 9999, "with": ["Alise", "Rin", "Mira", "Kael"]},
	 {"emoji": "🔥", "title": "Blue Fire", "pitch": "", "place": "Dion", "hours": 2, "with": []},
	 {"emoji": "x", "title": "Fourth", "pitch": "One too many.", "place": "Dion", "hours": 1, "with": []}
	]}`
	got := ParseSceneCards(answer, in)
	if len(got) != 2 {
		t.Fatalf("cards = %+v", got)
	}
	a, b := got[0], got[1]
	if a.Direction != "follow" || a.Emoji != "🌅" || a.Title != "The Morning After" || a.Place != "Giran" || a.Hours != 9 || strings.Join(a.With, ",") != "Rin" {
		t.Errorf("first = %+v", a)
	}
	if b.Direction != "character" || b.Emoji != "✨" || b.Place != "Giran" || b.Hours != MaxSceneHours || strings.Join(b.With, ",") != "Alise,Rin,Mira" {
		t.Errorf("second = %+v", b)
	}
}

func TestParseSceneCardsSurvivesBrokenAnswers(t *testing.T) {
	in := sceneInput()
	if got := ParseSceneCards("no idea", in); len(got) != 0 {
		t.Errorf("nonsense = %+v", got)
	}
	// Cut off mid-way: the cards that closed are kept.
	got := ParseSceneCards(`{"cards": [{"emoji": "🌧", "title": "Rain", "pitch": "It rains on Giran.", "place": "Giran", "hours": 3, "with": []}, {"emoji": "`, in)
	if len(got) != 1 || got[0].Pitch != "It rains on Giran." {
		t.Errorf("truncated = %+v", got)
	}
}

func TestSceneNudge(t *testing.T) {
	n := SceneNudge(SceneOpeningInput{PlayerName: "Kael", Pitch: "Dawn over the harbour.", Elapsed: "9 hours", Place: "Giran",
		Present: []OpeningChar{{Name: "Rin", Core: "a mage"}}})
	for _, want := range []string{"A new scene begins, 9 hours after the last one, at Giran", "Dawn over the harbour.", "Rin (a mage)", "Do not write Kael's"} {
		if !strings.Contains(n, want) {
			t.Errorf("nudge lacks %q: %s", want, n)
		}
	}
	if !strings.Contains(SceneNudge(SceneOpeningInput{PlayerName: "Kael"}), "None of the cast is here") {
		t.Error("an empty scene is not said to be empty")
	}
}
