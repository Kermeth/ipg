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
		ActorName: "Aria",
		ActorTags: []rules.Tag{{Slug: "sword-training", Polarity: 1}},
		Scene: []SceneEntity{
			{ID: "chr_9f2c1a7b40de", Name: "Bandit", Tags: []rules.Tag{{Slug: "guarded", Polarity: 1}}},
		},
		Vocabulary: []string{"wounded", "exposed"},
	})

	for _, want := range []string{
		"Aria", "sword-training(+1)", "guarded(+1)",
		"wounded, exposed", "do NOT", // the pre-commitment instruction
		// The model is shown a name and a short handle, never a store id: it has no reason to
		// reproduce hex accurately, and the grammar once could not even emit the underscore.
		"Bandit", "(id: t1)",
	} {
		if !strings.Contains(sys, want) {
			t.Errorf("prompt missing %q:\n%s", want, sys)
		}
	}

	// And not the world. Canon reaches the roll mechanically — a world rule carries a rider,
	// ActiveRiders feeds rules.Resolve — so the block here would be 600 tokens restating a
	// modifier the engine has already applied, on the shortest prompt in the app. A declared
	// and never-set Canon field argued otherwise for thirteen milestones; this is what stops
	// it coming back.
	if strings.Contains(sys, "## World") {
		t.Errorf("the referee was handed canon:\n%s", sys)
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
		if got := resolveTarget(answer, scene, "chr_pc", "Aria"); got != want {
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

// A consequence can now TAKE A CONDITION AWAY, and until it could, nothing in the game could.
//
// The grammar had no op field at all and normalizeOps forced every op to "add", with a comment
// saying so. `wounded` is until-healed, which ExpiresAt never clears, so the only way to lift
// one was the character sheet's manual button: a real campaign carried it for twenty-eight
// turns and two scenes of healing prose while the referee had no way to say what everyone
// could see.
func TestAReferecanRemoveACondition(t *testing.T) {
	raw := `{"kind":"mend","actor":"t1","target":"actor","actor_tags":[],"target_tags":["wounded"],
	 "on_miss":[{"op":"add","owner":"target","slug":"bleeding","polarity":-1}],
	 "on_partial":[{"op":"remove","owner":"target","slug":"wounded","polarity":-1}],
	 "on_full":[{"op":"remove","owner":"target","slug":"wounded","polarity":-1}]}`

	plan, err := parsePlan(raw, "en")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Kind != rules.KindMend {
		t.Errorf("kind = %q, want mend", plan.Kind)
	}
	if len(plan.OnFull) != 1 || plan.OnFull[0].Op != rules.OpRemove || plan.OnFull[0].Slug != "wounded" {
		t.Fatalf("the removal did not survive parsing: %+v", plan.OnFull)
	}
	// A removal needs only a slug and an owner — polarity and scope belong to the tag being
	// created, and there is none.
	if !plan.OnFull[0].Valid() {
		t.Error("a well-formed removal was rejected as invalid")
	}
	// And the other bands still add, because a failed mend should cost something.
	if len(plan.OnMiss) != 1 || plan.OnMiss[0].Op != rules.OpAdd {
		t.Errorf("the miss band lost its addition: %+v", plan.OnMiss)
	}
}

// Anything that is not one of the two known ops becomes an add.
//
// Not because the grammar allows it — it offers exactly two — but because a grammar KoboldCpp
// cannot parse is discarded silently and generation then runs unconstrained. Of the two
// possible defaults, only one cannot erase somebody's condition by accident.
func TestAnUnknownOpDefaultsToAdding(t *testing.T) {
	raw := `{"kind":"other","actor":"","target":"","actor_tags":[],"target_tags":[],
	 "on_miss":[{"op":"","owner":"actor","slug":"exposed","polarity":-1},
	            {"op":"destroy","owner":"actor","slug":"winded","polarity":-1}],
	 "on_partial":[],"on_full":[]}`

	plan, err := parsePlan(raw, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.OnMiss) != 2 {
		t.Fatalf("ops were dropped: %+v", plan.OnMiss)
	}
	for _, op := range plan.OnMiss {
		if op.Op != rules.OpAdd {
			t.Errorf("%q did not fall back to add", op.Slug)
		}
	}
}

// The player is a possible TARGET now, which they never were while they were the only possible
// actor. They answer to the same handle "owner" uses, and to their own name.
func TestThePlayerResolvesAsAnEntity(t *testing.T) {
	scene := []SceneEntity{{ID: "chr_aaa", Name: "Seraphina"}}
	for answer, want := range map[string]string{
		"actor":     "chr_pc",
		"Actor":     "chr_pc",
		"Trancos":   "chr_pc",
		"chr_pc":    "chr_pc",
		"t1":        "chr_aaa",
		"Seraphina": "chr_aaa",
		"":          "",
	} {
		if got := resolveTarget(answer, scene, "chr_pc", "Trancos"); got != want {
			t.Errorf("resolveTarget(%q) = %q, want %q", answer, got, want)
		}
	}
}

// The referee's grammar has to be able to say all of it: who acted, and that something was
// taken away. A silently discarded grammar is the failure this codebase documents most, so the
// shape is pinned rather than trusted.
//
// Removal is now enumerated rather than open -- a `remove` may only name a slug that has a row
// to clear, because removing a GRANTED tag matches nothing and is a silent no-op. So this makes
// its claim in two halves, and the second is the one that would otherwise rot back into "the
// referee can only ever add", which is the exact defect it was written for.
func TestTheGrammarCanNameAnActorAndRemoveATag(t *testing.T) {
	withRemovable := buildSkillCheckGrammar(nil, []string{"wounded", "cornered"}, false)
	for _, want := range []string{
		`\"actor\":`,     // who is attempting it
		`\"op\":\"add\"`, // the add arm
		`remop ::=`,      // and the remove arm exists at all
		`\"wounded\"`,    // naming something that actually has a row
		`"\"mend\""`,     // the kind a heal classifies as
	} {
		if !strings.Contains(withRemovable, want) {
			t.Errorf("the grammar cannot express %q:\n%s", want, withRemovable)
		}
	}
	// A slug nobody holds must be unemittable, which is the point of enumerating them at all.
	if strings.Contains(withRemovable, `\"armoured\"`) {
		t.Errorf("a slug that was never written reached the remove arm:\n%s", withRemovable)
	}

	// With nothing written in play there is nothing a removal could reach, so the arm is dropped
	// outright rather than left open over an empty set.
	bare := buildSkillCheckGrammar(nil, nil, false)
	if strings.Contains(bare, "remop") {
		t.Errorf("the remove arm survived with nothing removable:\n%s", bare)
	}
	if !strings.Contains(bare, `\"op\":\"add\"`) {
		t.Errorf("the add arm did not survive:\n%s", bare)
	}
}

// The prompt has to explain removal, because a referee that never removes anything is exactly
// what the last thirteen milestones had — and it was invisible, since adding a condition on a
// failed heal looks like a working referee.
func TestThePromptExplainsRemovalAndTheActor(t *testing.T) {
	sys := (&SkillCheck{}).systemPrompt(SkillCheckInput{ActorName: "Trancos"})
	for _, want := range []string{
		"remove",
		"healed",  // what a removal is FOR, in plain words
		`"actor"`, // who is attempting it
		"mend",    // the kind
	} {
		if !strings.Contains(sys, want) {
			t.Errorf("the prompt never mentions %q:\n%s", want, sys)
		}
	}
}

// A miss must not heal anybody, and the prompt alone does not hold that line.
//
// Measured: asked to fill in all three bands for a heal, a real model put `remove wounded` on
// the MISS band in two runs out of three — which makes the roll unlosable and the dice
// decoration. A miss may still take an ADVANTAGE away, because that is a cost rather than a
// relief, so this is a rule about polarity and not about removal.
func TestAMissCannotLiftAPenalty(t *testing.T) {
	raw := `{"kind":"mend","actor":"t1","target":"actor","actor_tags":[],"target_tags":[],
	 "on_miss":[{"op":"remove","owner":"target","slug":"wounded","polarity":-1},
	            {"op":"remove","owner":"actor","slug":"armed","polarity":1},
	            {"op":"add","owner":"target","slug":"bleeding","polarity":-1}],
	 "on_partial":[],"on_full":[{"op":"remove","owner":"target","slug":"wounded","polarity":-1}]}`

	plan, err := parsePlan(raw, "en")
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range plan.OnMiss {
		if op.Op == rules.OpRemove && op.Slug == "wounded" {
			t.Error("the miss band healed the wound, so the roll could not be failed")
		}
	}
	// The advantage being lost survives: a snapped lockpick is a real cost of missing.
	var lostArmed bool
	for _, op := range plan.OnMiss {
		if op.Op == rules.OpRemove && op.Slug == "armed" {
			lostArmed = true
		}
	}
	if !lostArmed {
		t.Errorf("a miss may take an advantage away, and this one did not: %+v", plan.OnMiss)
	}
	// And the success band is untouched — this rule is about the miss alone.
	if len(plan.OnFull) != 1 || plan.OnFull[0].Op != rules.OpRemove {
		t.Errorf("the full band lost its removal: %+v", plan.OnFull)
	}
}

// Once somebody other than the player can hold the dice, `actor` has to mean the ATTEMPTER —
// because `rules.OwnerActor` is the same string, and a consequence written against it resolves
// to whoever the Request's actor is. Two readings of one word put costs on the wrong sheet.
func TestThePinnedPromptNamesTheAttempter(t *testing.T) {
	s := &SkillCheck{}
	in := SkillCheckInput{
		ActorName: "Gate Guard",
		ActorID:   "chr_guard",
		ActorTags: []rules.Tag{{Slug: "armoured", Polarity: 1}},
		Pinned:    true,
		Scene: []SceneEntity{
			{ID: "chr_kess", Name: "Kess", Tags: []rules.Tag{{Slug: "exhausted", Polarity: -1}}},
		},
		PlayerInput: "Gate Guard tries to raise the alarm.",
	}
	got := s.systemPrompt(in)

	if !strings.Contains(got, "Who is attempting this") {
		t.Errorf("a pinned check still calls the attempter the player character:\n%s", got)
	}
	if !strings.Contains(got, "Gate Guard (id: "+PlayerHandle+")") {
		t.Errorf("the guard is not under the actor handle:\n%s", got)
	}
	// And the player is an ordinary entity to be acted on.
	if !strings.Contains(got, "Kess") {
		t.Errorf("the player is not in the scene, so there is nobody to act on:\n%s", got)
	}
}

// The unpinned prompt is unchanged, which is what keeps every measurement taken on it standing.
func TestTheUnpinnedPromptIsUnchanged(t *testing.T) {
	s := &SkillCheck{}
	in := SkillCheckInput{
		ActorName:   "Kess",
		ActorID:     "chr_kess",
		PlayerInput: "I put my shoulder to the door.",
	}
	got := s.systemPrompt(in)
	if !strings.Contains(got, "The player character") {
		t.Errorf("the ordinary prompt changed its heading:\n%s", got)
	}
	if strings.Contains(got, "Who is attempting this") {
		t.Errorf("the ordinary prompt grew the pinned heading:\n%s", got)
	}
}

// Pinning narrows the actor arm to one literal, AllowedMoves' discipline: a referee asked to
// price a guard's attempt cannot quietly reassign it to the player.
func TestAPinnedGrammarAllowsOneActor(t *testing.T) {
	pinned := buildSkillCheckGrammar(nil, nil, true)
	if !strings.Contains(pinned, `who   ::= "\"`+PlayerHandle+`\""`) {
		t.Errorf("the pinned grammar has no single-actor rule:\n%s", pinned)
	}
	if !strings.Contains(pinned, `",\"actor\":" who `) {
		t.Errorf("the root does not use the narrowed rule:\n%s", pinned)
	}

	// Unpinned it is the permissive name rule it has always been, byte for byte.
	open := buildSkillCheckGrammar(nil, nil, false)
	if strings.Contains(open, "who   ::=") {
		t.Errorf("the ordinary grammar grew an actor rule:\n%s", open)
	}
	if !strings.Contains(open, `",\"actor\":" name `) {
		t.Errorf("the ordinary root stopped using the name rule:\n%s", open)
	}
	if open != SkillCheckGrammar {
		t.Error("the ordinary grammar is no longer the frozen package var")
	}
}

// resolveTarget maps the handle, the name and the id to the ATTEMPTER, which is the player on
// nearly every turn and is not always.
func TestResolveTargetFollowsTheAttempter(t *testing.T) {
	scene := []SceneEntity{{ID: "chr_kess", Name: "Kess"}}
	for _, answer := range []string{PlayerHandle, "Gate Guard", "chr_guard"} {
		if got := resolveTarget(answer, scene, "chr_guard", "Gate Guard"); got != "chr_guard" {
			t.Errorf("resolveTarget(%q) = %q, want the attempter", answer, got)
		}
	}
	if got := resolveTarget("Kess", scene, "chr_guard", "Gate Guard"); got != "chr_kess" {
		t.Errorf("resolveTarget(\"Kess\") = %q, want the player in the scene", got)
	}
	if got := resolveTarget("t1", scene, "chr_guard", "Gate Guard"); got != "chr_kess" {
		t.Errorf("resolveTarget(\"t1\") = %q, want the first scene entity", got)
	}
}
