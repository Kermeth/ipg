package agents

import (
	"strings"
	"testing"

	"ipg/internal/rules"
)

// The cast the chronicler is allowed to name. Built as a ChronicleInput rather than a bare
// map because validation now needs more than the names: the places already on the map and the
// objectives that were offered are part of what "allowed" means.
func knownCast() ChronicleInput {
	return ChronicleInput{PlayerName: "Aria", Present: []string{"Torvin", "Barkeep"}}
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
		PlayerName:    "Aria",
		Present:       []string{"Torvin", "Barkeep"},
	})

	for _, want := range []string{"Aria (the player)", "Torvin", "Barkeep", "in Spanish"} {
		if !strings.Contains(sys, want) {
			t.Errorf("prompt missing %q:\n%s", want, sys)
		}
	}
	if !strings.Contains(sys, "exact name from the list") {
		t.Error("the prompt must constrain the model to known names")
	}

	// And it is not shown the world's rules, which is the sharper half of the same decision.
	// A chronicler that can see canon while it writes will conform the scene to it, and the
	// contradiction the plot checker exists to find is laundered before the checker ever runs.
	if strings.Contains(sys, "## World") {
		t.Errorf("the chronicler was handed canon:\n%s", sys)
	}
}

func TestRenderTranscriptLabelsSpeakers(t *testing.T) {
	got := renderTranscript([]Exchange{
		{Role: "player", Content: "I open the door."},
		{Role: "narrator", Content: "It groans."},
		{Role: "npc", Speaker: "Sera", Content: "Shut it, you'll let the cold in."},
		{Role: "npc", Speaker: "Torvin", Content: "Leave it open."},
		// A row from before store.Turn.Speaker existed.
		{Role: "npc", Content: "Somebody laughs."},
	})
	// By NAME. This pass decides who witnessed what, and for thirteen milestones every
	// character in the scene was rendered as the same three letters — so a fact could be
	// attributed to the wrong person, land in their digest, and come back next scene as a
	// character remembering something they never did. The whitelist catches an invented
	// person; it cannot catch a real one credited with somebody else's line.
	for _, want := range []string{
		"Player: I open", "Narrator: It groans",
		"Sera: Shut it", "Torvin: Leave it open", "NPC: Somebody laughs",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("transcript missing %q:\n%s", want, got)
		}
	}
	if renderTranscript(nil) == "" {
		t.Error("an empty scene should still render something the model can answer about")
	}
}

// The three arrays that became proposals rather than rows, all landing in one pass because
// this is the longest generation in the app and earns one measurement rather than three.
func proposalCast() ChronicleInput {
	return ChronicleInput{
		PlayerName:  "Aria",
		Present:     []string{"Torvin", "Barkeep"},
		KnownPlaces: []string{"The Drowned Crow"},
		// The real catalog rather than a hand-picked list, so a slug that leaves it takes
		// this test with it rather than passing against a copy that no longer exists.
		PlaceVocabulary: rules.PlaceConditionSlugs(),
		Objectives: []OpenObjective{
			{ID: "obj_ledger", Title: "Recover the harbour ledger", Progress: 1},
			{ID: "obj_forge", Title: "Buy back the forge", Progress: 0},
		},
	}
}

// A place the campaign already holds must not be proposed again at every scene end that
// happens in it, and a character is not a room.
func TestOnlyGenuinelyNewPlacesAreProposed(t *testing.T) {
	raw := `{"summary":"x","facts":[],"episodes":[],"updates":[],
	 "places":[{"name":"the drowned crow","description":"","conditions":[]},
	           {"name":"The Harbour Steps","description":"Wet stone down to the water.",
	            "conditions":["slippery","wounded","slippery","dim","crowded","packed"]},
	           {"name":"Torvin","description":"","conditions":[]},
	           {"name":"none","description":"","conditions":[]},
	           {"name":"","description":"","conditions":[]}],
	 "items":[],"objectives":[]}`

	ch, err := parseChronicle(raw, proposalCast())
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Places) != 1 || ch.Places[0].Name != "The Harbour Steps" {
		t.Fatalf("places = %+v", ch.Places)
	}
	// A place arrives usable now: a description, and whatever the scene showed. The condition
	// list is filtered hard — `wounded` is a CONDITION and never a room's, a repeat is dropped,
	// and MaxProposedConditions caps what is left, because each one is a rider on every roll
	// made there.
	if ch.Places[0].Description != "Wet stone down to the water." {
		t.Errorf("description = %q", ch.Places[0].Description)
	}
	got := strings.Join(ch.Places[0].Conditions, ",")
	if got != "slippery,dim,crowded" {
		t.Errorf("conditions = %q, want the first three the catalog knows and no repeats", got)
	}
	// The already-known one is skipped quietly; the other two are rejections worth recording.
	if len(ch.Rejected) != 3 {
		t.Errorf("rejections = %v", ch.Rejected)
	}
}

// An item's holder goes through the same whitelist witnesses do: an item held by somebody who
// does not exist is an invented character arriving through a side door.
func TestAnItemNeedsAHolderWhoExists(t *testing.T) {
	raw := `{"summary":"x","facts":[],"episodes":[],"updates":[],"places":[],
	 "items":[{"holder":"Torvin","item":"a rusted iron key","lost":false},
	          {"holder":"Gorlok the Unseen","item":"a black blade","lost":false},
	          {"holder":"Aria","item":"the item","lost":true}],
	 "objectives":[]}`

	ch, err := parseChronicle(raw, proposalCast())
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Items) != 1 {
		t.Fatalf("items = %+v", ch.Items)
	}
	// The article and the casing survive: an item IS a description, and "rusted iron key" is
	// not what anybody says.
	if ch.Items[0].Item != "a rusted iron key" || ch.Items[0].Holder != "Torvin" {
		t.Errorf("item = %+v", ch.Items[0])
	}
	if len(ch.Rejected) != 2 {
		t.Errorf("rejections = %v", ch.Rejected)
	}
}

// Objectives are addressed by handle, and a handle matching nothing resolves to NONE rather
// than to a guess: advancing the wrong quest is worse than advancing none, because nobody
// would think to look.
func TestAnObjectiveMoveNeedsAHandleThatResolves(t *testing.T) {
	raw := `{"summary":"x","facts":[],"episodes":[],"updates":[],"places":[],"items":[],
	 "objectives":[{"id":"o1","move":1,"status":"active","note":"the clerk talked"},
	               {"id":"o9","move":1,"status":"active","note":"nobody"},
	               {"id":"o1","move":1,"status":"active","note":"again"}]}`

	ch, err := parseChronicle(raw, proposalCast())
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Objectives) != 1 {
		t.Fatalf("objectives = %+v", ch.Objectives)
	}
	if ch.Objectives[0].ID != "obj_ledger" || ch.Objectives[0].Move != 1 {
		t.Errorf("objective = %+v", ch.Objectives[0])
	}
	// One unknown handle, and one attempt to move the same quest twice in a scene.
	if len(ch.Rejected) != 2 {
		t.Errorf("rejections = %v", ch.Rejected)
	}
}

// Completing a quest is the payload of the whole system, so it is downgraded to a proposal
// rather than applied: a model firing it unattended will fire it wrong, and unlike a
// disposition swing it is not reversible in the player's head. Nudging progress and marking
// something stuck are both reversible in a click, and are applied.
func TestClosingAnObjectiveIsDowngradedToAProposal(t *testing.T) {
	raw := `{"summary":"x","facts":[],"episodes":[],"updates":[],"places":[],"items":[],
	 "objectives":[{"id":"o1","move":1,"status":"achieved","note":"they got it"},
	               {"id":"o2","move":0,"status":"blocked","note":"the guild refused"}]}`

	ch, err := parseChronicle(raw, proposalCast())
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Objectives) != 2 {
		t.Fatalf("objectives = %+v", ch.Objectives)
	}
	if !ch.Objectives[0].NeedsConfirming {
		t.Error("an achieved quest was going to be applied unattended")
	}
	if ch.Objectives[1].NeedsConfirming {
		t.Error("marking something stuck needs no confirmation — it is a click to undo")
	}
}

// The grammar says -1|0|1, but a grammar KoboldCpp cannot parse is discarded silently and
// generation proceeds completely unconstrained. The cap is enforced here as well.
func TestAnObjectiveMovesOneRungPerSceneAtMost(t *testing.T) {
	raw := `{"summary":"x","facts":[],"episodes":[],"updates":[],"places":[],"items":[],
	 "objectives":[{"id":"o1","move":99,"status":"active","note":""},
	               {"id":"o2","move":-99,"status":"active","note":""}]}`

	ch, _ := parseChronicle(raw, proposalCast())
	if len(ch.Objectives) != 2 {
		t.Fatalf("%+v", ch.Objectives)
	}
	if ch.Objectives[0].Move != 1 || ch.Objectives[1].Move != -1 {
		t.Errorf("moves not capped: %+v", ch.Objectives)
	}
}

// Every scene that adds nothing must cost nothing: three empty arrays are the ordinary case,
// and a pass that invented a place every time would fill the review with noise.
func TestASceneThatChangesNothingProposesNothing(t *testing.T) {
	raw := `{"summary":"They talked.","facts":[],"episodes":[],"updates":[],
	 "places":[],"items":[],"objectives":[{"id":"o1","move":0,"status":"","note":"no change"}]}`

	ch, err := parseChronicle(raw, proposalCast())
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Places) != 0 || len(ch.Items) != 0 || len(ch.Objectives) != 0 {
		t.Errorf("something was proposed for a quiet scene: %+v", ch)
	}
	if len(ch.Rejected) != 0 {
		t.Errorf("a no-op was recorded as a rejection: %v", ch.Rejected)
	}
}

// The chronicler is offered objectives as handles for the reason the skill check offers
// targets as handles: a store id is a hex string a small model has no reason to reproduce, and
// the grammar's name class would not permit one anyway.
func TestTheChroniclerSeesObjectivesAsHandlesAndPlacesItKnows(t *testing.T) {
	sys := (&Chronicler{}).systemPrompt(proposalCast())
	for _, want := range []string{"[o1]", "[o2]", "Recover the harbour ledger", "underway", "The Drowned Crow"} {
		if !strings.Contains(sys, want) {
			t.Errorf("prompt missing %q:\n%s", want, sys)
		}
	}
	if strings.Contains(sys, "obj_ledger") {
		t.Error("a store id reached the chronicler")
	}
}
