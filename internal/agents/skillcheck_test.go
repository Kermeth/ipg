package agents

import (
	"strings"
	"testing"

	"ipg/internal/rules"
)

// The grammar can fail silently, so parsing must survive whatever an unconstrained model
// produces — including a markdown fence and prose around the JSON.
func TestParsePlanSurvivesUnconstrainedOutput(t *testing.T) {
	cases := map[string]string{
		"bare json":  `{"target":"bandit","actor_tags":["sword-training"],"target_tags":[],"on_miss":[],"on_partial":[],"on_full":[]}`,
		"fenced":     "```json\n{\"target\":\"bandit\",\"actor_tags\":[],\"target_tags\":[],\"on_miss\":[],\"on_partial\":[],\"on_full\":[]}\n```",
		"with prose": `Sure! Here is the result: {"target":"bandit","actor_tags":[],"target_tags":[],"on_miss":[],"on_partial":[],"on_full":[]} Hope that helps.`,
	}
	for name, raw := range cases {
		plan, err := parsePlan(raw, "en")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if plan.Target != "bandit" {
			t.Errorf("%s: target %q", name, plan.Target)
		}
	}

	if _, err := parsePlan("I cannot comply with that request.", "en"); err == nil {
		t.Error("prose with no JSON should fail rather than yield an empty plan")
	}
}

// The measured failure: a real model proposed wounded as a BENEFIT that expires next
// exchange. The catalog must overrule it.
func TestParsePlanCorrectsModelSemantics(t *testing.T) {
	raw := `{"target":"bandit","actor_tags":[],"target_tags":[],
	 "on_miss":[],"on_partial":[],
	 "on_full":[{"owner":"target","slug":"wounded","polarity":1,"scope":"exchange"}]}`

	plan, err := parsePlan(raw, "es")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.OnFull) != 1 {
		t.Fatalf("got %d ops", len(plan.OnFull))
	}
	op := plan.OnFull[0]
	if op.Polarity != -1 {
		t.Errorf("polarity %d — a wound is a penalty", op.Polarity)
	}
	if op.Scope != rules.ScopeUntilHealed {
		t.Errorf("scope %q — a wound outlives the exchange", op.Scope)
	}
	if op.Label != "herido" {
		t.Errorf("label %q — the catalog supplies the campaign's language", op.Label)
	}
	if op.Op != rules.OpAdd {
		t.Errorf("op %q should default to add", op.Op)
	}
}

func TestParsePlanNormalisesAndDeduplicatesSlugs(t *testing.T) {
	raw := `{"target":"The Bandit","actor_tags":["Sword Training","sword-training","  "],
	 "target_tags":[],"on_miss":[],"on_partial":[],"on_full":[]}`

	plan, err := parsePlan(raw, "en")
	if err != nil {
		t.Fatal(err)
	}
	// The target is an identifier, not a slug: it is resolved against the entities actually
	// present. Normalising it rewrote "chr_9f2c1a7b40de" into "chr-9f2c1a7b40de", which matched
	// nothing, so no consequence owned by "target" could ever be applied.
	if plan.Target != "The Bandit" {
		t.Errorf("target %q — it must survive parsing unchanged", plan.Target)
	}
	if len(plan.ActorTags) != 1 || plan.ActorTags[0] != "sword-training" {
		t.Errorf("actor tags %v — duplicates and blanks should be dropped", plan.ActorTags)
	}
}

// One bad entry must not cost the player their whole turn.
func TestUnusableOpsAreDroppedNotFatal(t *testing.T) {
	raw := `{"target":"bandit","actor_tags":[],"target_tags":[],"on_miss":[
	  {"owner":"","slug":"exposed","polarity":-1,"scope":"scene"},
	  {"owner":"actor","slug":"","polarity":-1,"scope":"scene"},
	  {"owner":"actor","slug":"exposed","polarity":-1,"scope":"scene"}
	],"on_partial":[],"on_full":[]}`

	plan, err := parsePlan(raw, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.OnMiss) != 1 || plan.OnMiss[0].Slug != "exposed" {
		t.Fatalf("expected only the usable op, got %+v", plan.OnMiss)
	}
}

func TestConsequencesMapsToTheEngine(t *testing.T) {
	plan := CheckPlan{
		OnMiss: []rules.TagOp{{Op: rules.OpAdd, Owner: rules.OwnerActor, Slug: "exposed", Polarity: -1, Scope: rules.ScopeScene}},
		OnFull: []rules.TagOp{{Op: rules.OpAdd, Owner: rules.OwnerTarget, Slug: "wounded", Polarity: -1, Scope: rules.ScopeUntilHealed}},
	}
	c := plan.Consequences()
	if len(c.For(rules.Miss)) != 1 || len(c.For(rules.Full)) != 1 || len(c.For(rules.Partial)) != 0 {
		t.Fatalf("%+v", c)
	}
}

func TestSkillCheckPromptCarriesSceneAndVocabulary(t *testing.T) {
	sys := (&SkillCheck{}).systemPrompt(SkillCheckInput{
		Canon:     "- [law] Magic is chaotic",
		ActorName: "Aria",
		ActorTags: []rules.Tag{{Slug: "sword-training", Polarity: 1}},
		Scene: []SceneEntity{
			{ID: "chr_9f2c1a7b40de", Name: "Bandit", Tags: []rules.Tag{{Slug: "guarded", Polarity: 1}}},
		},
		Vocabulary: []string{"wounded", "exposed"},
	})

	for _, want := range []string{
		"Magic is chaotic", "Aria", "sword-training(+1)", "guarded(+1)",
		"wounded, exposed", "do NOT", // the pre-commitment instruction
		// The model is shown a name and a short handle, never a store id: it has no reason to
		// reproduce hex accurately, and the grammar once could not even emit the underscore.
		"Bandit", "(id: t1)",
	} {
		if !strings.Contains(sys, want) {
			t.Errorf("prompt missing %q:\n%s", want, sys)
		}
	}
}

// The referee names a target, and that answer has to become a real entity — otherwise every
// consequence owned by "target" is dropped and an attack leaves no mark on anyone.
func TestResolveTargetAcceptsHandleNameOrID(t *testing.T) {
	scene := []SceneEntity{
		{ID: "chr_aaa", Name: "Bandit"},
		{ID: "chr_bbb", Name: "Torvin the Smith"},
	}

	for answer, want := range map[string]string{
		"t1":               "chr_aaa",
		"t2":               "chr_bbb",
		"T2":               "chr_bbb",
		"Bandit":           "chr_aaa",
		"bandit":           "chr_aaa",
		"Torvin the Smith": "chr_bbb",
		"chr_bbb":          "chr_bbb",
		"  t1  ":           "chr_aaa",
		"":                 "",
		// Better no target at all than one who is not there: the consequences would attach
		// to an entity that does not exist.
		"the innkeeper": "",
		"t3":            "",
	} {
		if got := resolveTarget(answer, scene); got != want {
			t.Errorf("resolveTarget(%q) = %q, want %q", answer, got, want)
		}
	}
}

func TestEmptySceneRendersCleanly(t *testing.T) {
	sys := (&SkillCheck{}).systemPrompt(SkillCheckInput{ActorName: "Aria"})
	if strings.Contains(sys, "## Others present") {
		t.Error("an empty scene section should be omitted")
	}
	if !strings.Contains(sys, "no tags") {
		t.Error("a character with no tags should say so rather than render an empty list")
	}
}

// A store id must never reach the prompt: the model is given a name and a handle instead.
func TestPromptNeverShowsAStoreID(t *testing.T) {
	sys := (&SkillCheck{}).systemPrompt(SkillCheckInput{
		ActorName: "Aria",
		Scene:     []SceneEntity{{ID: "chr_9f2c1a7b40de", Name: "Bandit"}},
	})
	if strings.Contains(sys, "chr_9f2c1a7b40de") {
		t.Errorf("the store id leaked into the prompt:\n%s", sys)
	}
	if !strings.Contains(sys, "Bandit (id: t1)") {
		t.Errorf("entity not offered by name and handle:\n%s", sys)
	}
}

// A model saying "nothing happens" by naming a tag "none" would attach a meaningless tag.
// An empty list is the correct way to say a band costs nothing.
func TestPlaceholderSlugsAreRejected(t *testing.T) {
	raw := `{"target":"bandit","actor_tags":[],"target_tags":[],
	 "on_miss":[{"owner":"actor","slug":"none","polarity":1}],
	 "on_partial":[{"owner":"actor","slug":"nada","polarity":1}],
	 "on_full":[{"owner":"target","slug":"disarmed","polarity":-1}]}`

	plan, err := parsePlan(raw, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.OnMiss) != 0 {
		t.Errorf("placeholder slug survived: %+v", plan.OnMiss)
	}
	if len(plan.OnPartial) != 0 {
		t.Errorf("Spanish placeholder survived: %+v", plan.OnPartial)
	}
	// A real consequence is untouched.
	if len(plan.OnFull) != 1 || plan.OnFull[0].Slug != "disarmed" {
		t.Errorf("real consequence lost: %+v", plan.OnFull)
	}
}

// A referee offered "the Copper Kettle (id: t3)" will swing at the building. Places reach the
// skill check as condition SLUGS and nothing else — no name, no description, and never in the
// entity list.
func TestTheRefereeIsNeverOfferedTheBuilding(t *testing.T) {
	in := SkillCheckInput{
		ActorName:       "Kess",
		Scene:           []SceneEntity{{ID: "chr_1", Name: "Torvin"}},
		PlaceConditions: []string{"pitch-dark", "cramped"},
		PlayerInput:     "I swing at Torvin.",
	}
	prompt := (&SkillCheck{}).systemPrompt(in)

	if !strings.Contains(prompt, "pitch-dark") || !strings.Contains(prompt, "cramped") {
		t.Errorf("the referee was not told what the room is like:\n%s", prompt)
	}
	// The line that stops the model copying them into actor_tags, where they match nothing on
	// the actor and land in IgnoredSlugs — harmless, and noise in the one log that matters.
	if !strings.Contains(prompt, "already affect the roll") {
		t.Errorf("the referee was not told the room is already counted:\n%s", prompt)
	}
	for _, forbidden := range []string{"Copper Kettle", "The Cellar"} {
		if strings.Contains(prompt, forbidden) {
			t.Errorf("a place name reached the referee: %q", forbidden)
		}
	}
}

// The load-bearing withholding. A referee that knows the player needs this roll to succeed
// will decide that it does — it is already choosing the consequences for all three bands, and
// handing it the stakes turns a check into a formality.
func TestTheRefereeIsNeverToldWhatIsAtStake(t *testing.T) {
	prompt := (&SkillCheck{}).systemPrompt(SkillCheckInput{
		ActorName:   "Kess",
		Scene:       []SceneEntity{{ID: "chr_1", Name: "Torvin"}},
		PlayerInput: "I pick the lock on the clerk's desk.",
	})
	for _, forbidden := range []string{"working on", "ledger", "nearly there", "objective"} {
		if strings.Contains(strings.ToLower(prompt), strings.ToLower(forbidden)) {
			t.Errorf("the referee's prompt mentions %q:\n%s", forbidden, prompt)
		}
	}
	// And there is no field to put one in, which is the half that survives a refactor.
	if strings.Contains(prompt, "What Kess is working on") {
		t.Error("objectives reached the skill check")
	}
}
