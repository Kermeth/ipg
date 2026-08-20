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
	if plan.Target != "the-bandit" {
		t.Errorf("target %q not normalised", plan.Target)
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
			{ID: "bandit", Tags: []rules.Tag{{Slug: "guarded", Polarity: 1}}},
		},
		Vocabulary: []string{"wounded", "exposed"},
	})

	for _, want := range []string{
		"Magic is chaotic", "Aria", "sword-training(+1)", "bandit", "guarded(+1)",
		"wounded, exposed", "do NOT", // the pre-commitment instruction
	} {
		if !strings.Contains(sys, want) {
			t.Errorf("prompt missing %q:\n%s", want, sys)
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
