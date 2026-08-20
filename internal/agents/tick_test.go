package agents

import (
	"strings"
	"testing"
)

func TestParseTick(t *testing.T) {
	raw := `{"event":"The guild refused to hear his petition","short_term_goal":"Find leverage over the guild master","goal_status":"blocked","next_step":"Question the caravan master","involves_player":false}`

	got, err := parseTick(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Event == "" || got.GoalStatus != "blocked" || got.InvolvesPlayer {
		t.Fatalf("%+v", got)
	}
	if got.NextStep != "Question the caravan master" {
		t.Errorf("next step %q", got.NextStep)
	}
}

// A tick with no event has nothing to record, so it is a failure rather than a silent no-op.
func TestTickWithoutAnEventFails(t *testing.T) {
	if _, err := parseTick(`{"event":"  ","short_term_goal":"x","goal_status":"active","next_step":"","involves_player":false}`); err == nil {
		t.Error("an empty event should fail")
	}
	if _, err := parseTick("the guild did something"); err == nil {
		t.Error("prose with no JSON should fail")
	}
}

// An unrecognised status must leave the goal where it was rather than guessing at it.
func TestUnknownStatusIsCleared(t *testing.T) {
	got, err := parseTick(`{"event":"Something happened","short_term_goal":"x","goal_status":"vibing","next_step":"y","involves_player":false}`)
	if err != nil {
		t.Fatal(err)
	}
	if got.GoalStatus != "" {
		t.Errorf("status %q should have been cleared", got.GoalStatus)
	}
	if got.ShortTermGoal != "x" {
		t.Error("the rest of the tick should survive")
	}
}

func TestParseTickSurvivesFencedOutput(t *testing.T) {
	raw := "```json\n{\"event\":\"A thing happened\",\"short_term_goal\":\"\",\"goal_status\":\"active\",\"next_step\":\"\",\"involves_player\":true}\n```"
	got, err := parseTick(raw)
	if err != nil || !got.InvolvesPlayer {
		t.Fatalf("%+v %v", got, err)
	}
}

// The tick must not invent people off-screen, where the player has no chance to object.
func TestTickPromptConstrainsTheCast(t *testing.T) {
	sys := (&Tick{}).systemPrompt(TickInput{
		NarrativeLang: "en",
		Canon:         "- [tone] Grim",
		Others:        []string{"Torvin", "Warriors of Winda"},
		PlayerName:    "Aria",
	})
	for _, want := range []string{"Torvin", "Warriors of Winda", "Aria (the player)", "Never invent new people", "ONE plausible step"} {
		if !strings.Contains(sys, want) {
			t.Errorf("prompt missing %q:\n%s", want, sys)
		}
	}
	// Failure must be a legitimate outcome, or the world only ever ratchets forward.
	if !strings.Contains(sys, "may fail") {
		t.Error("the prompt should permit a goal to go nowhere")
	}
}

func TestTickSituationRendersState(t *testing.T) {
	got := (&Tick{}).situation(TickInput{
		Kind: TickFaction, Name: "Warriors of Winda",
		Description:   "Sworn to a legendary sorceress.",
		LongTermGoal:  "Restore Winda's name",
		ShortTermGoal: "Recover the reliquary",
		GoalStatus:    "blocked",
		NextStep:      "Question the caravan master",
		Elapsed:       "Three days",
	})
	for _, want := range []string{
		"The faction: Warriors of Winda", "Restore Winda's name",
		"Recover the reliquary (blocked)", "Was about to: Question", "Three days has passed",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("situation missing %q:\n%s", want, got)
		}
	}

	// A character with nothing set still renders something answerable.
	bare := (&Tick{}).situation(TickInput{Kind: TickNPC, Name: "Someone"})
	if !strings.Contains(bare, "The character: Someone") {
		t.Errorf("bare situation: %q", bare)
	}
}

// Without prior attempts a tick repeats itself; the situation must carry them.
func TestSituationCarriesPriorAttempts(t *testing.T) {
	got := (&Tick{}).situation(TickInput{
		Kind: TickNPC, Name: "Torvin",
		ShortTermGoal: "Find leverage",
		Recent: []string{
			"He cornered the caravan master, who refused to talk",
			"He searched the guild ledgers and found nothing",
		},
	})
	if !strings.Contains(got, "Already tried") {
		t.Errorf("prior attempts missing:\n%s", got)
	}
	if !strings.Contains(got, "cornered the caravan master") {
		t.Errorf("the attempt itself is missing:\n%s", got)
	}

	// With nothing tried, the heading must not appear at all.
	bare := (&Tick{}).situation(TickInput{Kind: TickNPC, Name: "Torvin"})
	if strings.Contains(bare, "Already tried") {
		t.Error("an empty heading was rendered")
	}
}

// The instruction not to repeat is what actually stops the loop.
func TestPromptForbidsRepeating(t *testing.T) {
	sys := (&Tick{}).systemPrompt(TickInput{NarrativeLang: "en"})
	if !strings.Contains(sys, "do NOT repeat it") {
		t.Errorf("prompt does not forbid repetition:\n%s", sys)
	}
}
