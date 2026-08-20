package agents

import (
	"strings"
	"testing"
)

func knownCast() map[string]string {
	return map[string]string{"aria": "Aria", "torvin": "Torvin", "barkeep": "Barkeep"}
}

func TestParseChronicleHappyPath(t *testing.T) {
	raw := `{"summary":"They found the miller dead.",
	 "facts":[{"text":"The miller was found dead by the river","witnesses":["Aria","Torvin"],"salience":4}],
	 "episodes":[{"entity":"Torvin","text":"He saw the body and said nothing","salience":3}],
	 "updates":[{"entity":"Torvin","disposition_delta":1,"reason":"they kept his secret","short_term_goal":"Find the killer","goal_status":"active"}]}`

	ch, err := parseChronicle(raw, knownCast())
	if err != nil {
		t.Fatal(err)
	}
	if ch.Summary == "" || len(ch.Facts) != 1 || len(ch.Episodes) != 1 || len(ch.Updates) != 1 {
		t.Fatalf("%+v", ch)
	}
	if len(ch.Facts[0].Witnesses) != 2 {
		t.Errorf("witnesses %v", ch.Facts[0].Witnesses)
	}
	if len(ch.Rejected) != 0 {
		t.Errorf("nothing should have been rejected: %v", ch.Rejected)
	}
	if ch.Raw == "" {
		t.Error("raw output must be retained for the audit trail")
	}
}

// The chronicler must not be able to invent people. An unknown name is the most likely way a
// pass corrupts a campaign, so it is rejected and recorded rather than stored.
func TestUnknownEntitiesAreRejectedAndRecorded(t *testing.T) {
	raw := `{"summary":"A scene happened.",
	 "facts":[{"text":"Something occurred","witnesses":["Aria","Gorlok the Unseen"],"salience":3}],
	 "episodes":[{"entity":"Gorlok the Unseen","text":"He watched","salience":3}],
	 "updates":[{"entity":"Gorlok the Unseen","disposition_delta":2,"reason":"x","short_term_goal":"","goal_status":"active"}]}`

	ch, err := parseChronicle(raw, knownCast())
	if err != nil {
		t.Fatal(err)
	}

	// The fact survives with only the real witness.
	if len(ch.Facts) != 1 || len(ch.Facts[0].Witnesses) != 1 || ch.Facts[0].Witnesses[0] != "Aria" {
		t.Errorf("facts %+v", ch.Facts)
	}
	// The invented character gets no memory and no state change.
	if len(ch.Episodes) != 0 {
		t.Errorf("episode stored for an invented entity: %+v", ch.Episodes)
	}
	if len(ch.Updates) != 0 {
		t.Errorf("update applied to an invented entity: %+v", ch.Updates)
	}
	if len(ch.Rejected) != 3 {
		t.Errorf("expected three rejections recorded, got %v", ch.Rejected)
	}
}

// A fact nobody witnessed can never be retrieved, so storing it would only waste space and
// mislead anyone reading the database.
func TestFactWithNoKnownWitnessIsDropped(t *testing.T) {
	raw := `{"summary":"x","facts":[{"text":"A secret nobody saw","witnesses":["Nobody"],"salience":5}],
	 "episodes":[],"updates":[]}`

	ch, err := parseChronicle(raw, knownCast())
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Facts) != 0 {
		t.Errorf("unwitnessed fact was kept: %+v", ch.Facts)
	}
	if len(ch.Rejected) == 0 {
		t.Error("the drop should have been recorded")
	}
}

// One scene can nudge a relationship, never transform it. Without the cap a runaway pass
// could swing an NPC from devoted to hostile in a single exchange.
func TestDispositionDeltaIsCapped(t *testing.T) {
	raw := `{"summary":"x","facts":[],"episodes":[],
	 "updates":[{"entity":"Torvin","disposition_delta":99,"reason":"y","short_term_goal":"","goal_status":"active"},
	            {"entity":"Aria","disposition_delta":-99,"reason":"y","short_term_goal":"","goal_status":"active"}]}`

	ch, err := parseChronicle(raw, knownCast())
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Updates) != 2 {
		t.Fatalf("%+v", ch.Updates)
	}
	if ch.Updates[0].DispositionDelta != 2 || ch.Updates[1].DispositionDelta != -2 {
		t.Errorf("deltas not capped: %+v", ch.Updates)
	}
}

func TestSalienceIsClampedOnExtraction(t *testing.T) {
	raw := `{"summary":"x",
	 "facts":[{"text":"a","witnesses":["Aria"],"salience":99}],
	 "episodes":[{"entity":"Aria","text":"b","salience":-4}],"updates":[]}`

	ch, _ := parseChronicle(raw, knownCast())
	if ch.Facts[0].Salience != 5 {
		t.Errorf("fact salience %d", ch.Facts[0].Salience)
	}
	if ch.Episodes[0].Salience != 1 {
		t.Errorf("episode salience %d", ch.Episodes[0].Salience)
	}
}

func TestUnknownGoalStatusIsDiscardedNotStored(t *testing.T) {
	raw := `{"summary":"x","facts":[],"episodes":[],
	 "updates":[{"entity":"Torvin","disposition_delta":0,"reason":"","short_term_goal":"Do a thing","goal_status":"vibing"}]}`

	ch, _ := parseChronicle(raw, knownCast())
	if len(ch.Updates) != 1 {
		t.Fatal("the update itself should survive")
	}
	if ch.Updates[0].GoalStatus != "" {
		t.Errorf("invalid status %q should have been cleared", ch.Updates[0].GoalStatus)
	}
	if ch.Updates[0].ShortTermGoal != "Do a thing" {
		t.Error("the valid part of the update should be kept")
	}
}

// Names are matched case-insensitively and returned in canonical form, since the model
// echoes whatever casing appeared in the transcript.
func TestEntityNamesAreCanonicalised(t *testing.T) {
	raw := `{"summary":"x","facts":[{"text":"a","witnesses":["  TORVIN "],"salience":3}],
	 "episodes":[{"entity":"torvin","text":"b","salience":3}],"updates":[]}`

	ch, _ := parseChronicle(raw, knownCast())
	if len(ch.Facts) != 1 || ch.Facts[0].Witnesses[0] != "Torvin" {
		t.Errorf("witness not canonicalised: %+v", ch.Facts)
	}
	if len(ch.Episodes) != 1 || ch.Episodes[0].Entity != "Torvin" {
		t.Errorf("entity not canonicalised: %+v", ch.Episodes)
	}
}

// The grammar can fail silently, so the parser must handle raw model output.
func TestParseChronicleSurvivesFencedOutput(t *testing.T) {
	raw := "```json\n{\"summary\":\"ok\",\"facts\":[],\"episodes\":[],\"updates\":[]}\n```"
	ch, err := parseChronicle(raw, knownCast())
	if err != nil || ch.Summary != "ok" {
		t.Fatalf("%+v %v", ch, err)
	}

	if _, err := parseChronicle("I cannot help with that.", knownCast()); err == nil {
		t.Error("prose with no JSON should fail rather than yield an empty chronicle")
	}
}

func TestChroniclerPromptListsOnlyKnownCharacters(t *testing.T) {
	sys := (&Chronicler{}).systemPrompt(ChronicleInput{
		NarrativeLang: "es",
		Canon:         "- [law] Magic is chaotic",
		PlayerName:    "Aria",
		Present:       []string{"Torvin", "Barkeep"},
	})

	for _, want := range []string{"Aria (the player)", "Torvin", "Barkeep", "Magic is chaotic", "in Spanish"} {
		if !strings.Contains(sys, want) {
			t.Errorf("prompt missing %q:\n%s", want, sys)
		}
	}
	if !strings.Contains(sys, "exact name from the list") {
		t.Error("the prompt must constrain the model to known names")
	}
}

func TestRenderTranscriptLabelsSpeakers(t *testing.T) {
	got := renderTranscript([]Exchange{
		{Role: "player", Content: "I open the door."},
		{Role: "narrator", Content: "It groans."},
		{Role: "npc", Content: "Shut it, you'll let the cold in."},
	})
	for _, want := range []string{"Player: I open", "Narrator: It groans", "NPC: Shut it"} {
		if !strings.Contains(got, want) {
			t.Errorf("transcript missing %q:\n%s", want, got)
		}
	}
	if renderTranscript(nil) == "" {
		t.Error("an empty scene should still render something the model can answer about")
	}
}
