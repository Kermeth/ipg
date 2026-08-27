package agents

import (
	"fmt"
	"strings"
	"testing"

	"ipg/internal/rules"
)

var testRuleKinds = []string{"premise", "law", "tone", "constraint"}

func testActionKinds() []string { return rules.ActionKinds() }

func TestParseLoreRulesFilesTheWorld(t *testing.T) {
	out := `{"rules":[` +
		`{"kind":"premise","text":"The crown has not sat in the capital for nine years.","weight":5,"rider":null},` +
		`{"kind":"tone","text":"Debts outlive the people who signed them.","weight":3,"rider":null}` +
		`]}`

	got, err := ParseLoreRules(out, testRuleKinds, testActionKinds(), "en")
	if err != nil {
		t.Fatalf("ParseLoreRules: %v", err)
	}
	if len(got.Rules) != 2 {
		t.Fatalf("rules = %d, want 2", len(got.Rules))
	}
	if got.Rules[0].Kind != "premise" || got.Rules[0].Weight != 5 {
		t.Errorf("first rule = %+v", got.Rules[0])
	}
	// A premise with no mechanics is the common case and must stay that way: a grammar that
	// forced a rider onto one would produce an invented modifier every time.
	if got.Rules[0].Rider != nil || got.Rules[0].RiderDropped {
		t.Errorf("a flavour rule grew mechanics: %+v", got.Rules[0])
	}
}

// The one case that justifies allowing riders at all.
func TestParseLoreRulesKeepsAWellFormedRider(t *testing.T) {
	kind := testActionKinds()[0]
	out := `{"rules":[{"kind":"law","text":"Magic is chaotic and every spell risks taking something back.",` +
		`"weight":4,"rider":{"when":{"always":false,"any_tag":[],"action_kind":["` + kind + `"]},` +
		`"apply":[{"slug":"chaotic-magic","polarity":-1}],` +
		`"on_miss":[{"op":"add","owner":"actor","slug":"backfire","polarity":-1}],` +
		`"on_partial":[],"on_full":[]}}]}`

	got, err := ParseLoreRules(out, testRuleKinds, testActionKinds(), "en")
	if err != nil {
		t.Fatalf("ParseLoreRules: %v", err)
	}
	if len(got.Rules) != 1 || got.Rules[0].Rider == nil {
		t.Fatalf("rules = %+v", got.Rules)
	}
	r := got.Rules[0].Rider
	if len(r.When.ActionKind) != 1 || r.When.ActionKind[0] != kind {
		t.Errorf("action kinds = %v", r.When.ActionKind)
	}
	if len(r.Apply) != 1 || r.Apply[0].Polarity != -1 || r.Apply[0].Slug != "chaotic-magic" {
		t.Errorf("apply = %+v", r.Apply)
	}
	// A label is never taken from the model, so an unknown slug labels itself.
	if r.Apply[0].Label == "" {
		t.Error("a modifier reached the roll with no label to show in the arithmetic")
	}
	if len(r.OnMiss) != 1 || !r.OnMiss[0].Valid() {
		t.Errorf("on_miss = %+v", r.OnMiss)
	}
	// Scope comes from the catalog, never from the model: a model choosing lifetimes is how a
	// missed roll ends up writing something permanent.
	if !r.OnMiss[0].Scope.Valid() {
		t.Errorf("consequence scope = %q", r.OnMiss[0].Scope)
	}
}

// The silent failure this whole vocabulary exists to prevent: an action kind the engine does
// not match saves, shows as active, and never fires once.
func TestParseLoreRulesDropsAnUnknownActionKind(t *testing.T) {
	out := `{"rules":[{"kind":"law","text":"Magic is chaotic.","weight":3,` +
		`"rider":{"when":{"always":false,"any_tag":[],"action_kind":["sorcery"]},` +
		`"apply":[{"slug":"chaotic-magic","polarity":-1}],"on_miss":[],"on_partial":[],"on_full":[]}}]}`

	got, err := ParseLoreRules(out, testRuleKinds, testActionKinds(), "en")
	if err != nil {
		t.Fatalf("ParseLoreRules: %v", err)
	}
	if len(got.Rules) != 1 {
		t.Fatalf("rules = %+v", got.Rules)
	}
	// "sorcery" was the only condition, so the rider could never have fired. Dropped whole —
	// and the sentence survives, because it is still a true thing about the world.
	if got.Rules[0].Rider != nil {
		t.Errorf("an unfireable rider was kept: %+v", got.Rules[0].Rider)
	}
	if !got.Rules[0].RiderDropped {
		t.Error("the drop was silent")
	}
	if got.Rules[0].Text == "" {
		t.Error("dropping the mechanics took the rule with it")
	}
	if len(got.Rejected) == 0 {
		t.Error("nothing was recorded for the author to read")
	}
}

// Predicate.Matches returns false for a predicate with no conditions, so a rider like this is
// inert while looking completely normal on screen. It is the worst outcome available here.
func TestParseLoreRulesDropsARiderThatCanNeverFire(t *testing.T) {
	out := `{"rules":[{"kind":"law","text":"The dead do not return.","weight":4,` +
		`"rider":{"when":{"always":false,"any_tag":[],"action_kind":[]},` +
		`"apply":[{"slug":"grave-bound","polarity":-1}],"on_miss":[],"on_partial":[],"on_full":[]}}]}`

	got, err := ParseLoreRules(out, testRuleKinds, testActionKinds(), "en")
	if err != nil {
		t.Fatalf("ParseLoreRules: %v", err)
	}
	if got.Rules[0].Rider != nil || !got.Rules[0].RiderDropped {
		t.Errorf("rule = %+v", got.Rules[0])
	}
}

// The mirror case: conditions but nothing to do when they are met.
func TestParseLoreRulesDropsARiderWithNoEffects(t *testing.T) {
	out := `{"rules":[{"kind":"law","text":"Iron burns the fae.","weight":3,` +
		`"rider":{"when":{"always":true,"any_tag":[],"action_kind":[]},` +
		`"apply":[],"on_miss":[],"on_partial":[],"on_full":[]}}]}`

	got, err := ParseLoreRules(out, testRuleKinds, testActionKinds(), "en")
	if err != nil {
		t.Fatalf("ParseLoreRules: %v", err)
	}
	if got.Rules[0].Rider != nil || !got.Rules[0].RiderDropped {
		t.Errorf("rule = %+v", got.Rules[0])
	}
}

// The catalog overrules the model on what a tag MEANS, exactly as it does for a skill check's
// consequences. The model picks which tag; polarity, scope and label come from internal/rules.
func TestParseLoreRulesLetsTheCatalogOverruleTheModel(t *testing.T) {
	known := rules.CatalogSlugs()
	if len(known) == 0 {
		t.Skip("no condition catalog to check against")
	}
	slug := known[0]
	canonical, ok := rules.Canonical(slug)
	if !ok {
		t.Fatalf("%q is in CatalogSlugs but not Canonical", slug)
	}
	// Propose the opposite polarity to whatever the catalog says.
	wrong := -canonical.Polarity
	out := `{"rules":[{"kind":"law","text":"The world is against you.","weight":3,` +
		`"rider":{"when":{"always":true,"any_tag":[],"action_kind":[]},` +
		`"apply":[{"slug":"` + slug + `","polarity":` + itoa(wrong) + `}],` +
		`"on_miss":[],"on_partial":[],"on_full":[]}}]}`

	got, err := ParseLoreRules(out, testRuleKinds, testActionKinds(), "en")
	if err != nil {
		t.Fatalf("ParseLoreRules: %v", err)
	}
	if got.Rules[0].Rider == nil {
		t.Fatal("the rider was dropped")
	}
	if p := got.Rules[0].Rider.Apply[0].Polarity; p != canonical.Polarity {
		t.Errorf("polarity = %d, want the catalog's %d", p, canonical.Polarity)
	}
}

// A grammar KoboldCpp cannot parse is discarded silently and generation continues completely
// unconstrained, so nothing here may assume the grammar held.
func TestParseLoreRulesValidatesAsIfNoGrammarHeld(t *testing.T) {
	out := "```json\n" + `{"rules":[` +
		`{"kind":"LAW","text":"Magic is chaotic.","weight":97,` +
		`"rider":{"when":{"always":true,"any_tag":["  "],"action_kind":[]},` +
		`"apply":[{"slug":"none","polarity":4}],` +
		`"on_miss":[{"op":"destroy","owner":"everyone","slug":"x","polarity":1},` +
		`{"op":"add","owner":"actor","slug":"shaken","polarity":-1}],` +
		`"on_partial":[],"on_full":[]}},` +
		`{"kind":"prophecy","text":"This kind does not exist.","weight":3,"rider":null}` +
		"]}\n```"

	got, err := ParseLoreRules(out, testRuleKinds, testActionKinds(), "en")
	if err != nil {
		t.Fatalf("ParseLoreRules: %v", err)
	}
	if len(got.Rules) != 1 {
		t.Fatalf("rules = %+v (the unknown kind should be gone)", got.Rules)
	}
	r := got.Rules[0]
	if r.Kind != "law" {
		t.Errorf("kind = %q, want it lowercased to a known one", r.Kind)
	}
	if r.Weight != 5 {
		t.Errorf("weight = %d, want it clamped to 5", r.Weight)
	}
	if r.Rider == nil {
		t.Fatal("the rider was dropped, but one consequence was salvageable")
	}
	// "none" is a placeholder and 4 is not a polarity; "destroy"/"everyone" is not an op.
	if len(r.Rider.Apply) != 0 {
		t.Errorf("apply = %+v, want the placeholder dropped", r.Rider.Apply)
	}
	if len(r.Rider.OnMiss) != 1 || r.Rider.OnMiss[0].Slug != "shaken" {
		t.Errorf("on_miss = %+v", r.Rider.OnMiss)
	}
	if len(r.Rider.When.AnyTag) != 0 {
		t.Errorf("any_tag kept a blank: %+v", r.Rider.When.AnyTag)
	}
}

func TestParseLoreRulesCapsAndDeduplicates(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"rules":[`)
	for i := 0; i < MaxRules+5; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"kind":"tone","text":"Rule number ` + itoa(i) + ` about the world.","weight":2,"rider":null}`)
	}
	// A duplicate of the first, which must not take a slot.
	b.WriteString(`,{"kind":"tone","text":"Rule number 0 about the world.","weight":2,"rider":null}]}`)

	got, err := ParseLoreRules(b.String(), testRuleKinds, testActionKinds(), "en")
	if err != nil {
		t.Fatalf("ParseLoreRules: %v", err)
	}
	if len(got.Rules) != MaxRules {
		t.Errorf("rules = %d, want capped at %d", len(got.Rules), MaxRules)
	}
	seen := map[string]bool{}
	for _, r := range got.Rules {
		if seen[r.Text] {
			t.Errorf("duplicate rule text %q", r.Text)
		}
		seen[r.Text] = true
	}
}

func TestParseLoreFactions(t *testing.T) {
	out := `{"factions":[{"name":"the ashen circle","summary":"Money-lenders who own half the city.",` +
		`"ideology":"A debt is a form of ownership.","long_term_goal":"Hold the paper on every guild",` +
		`"short_term_goal":"","tenets":["Never forgive a debt","Collect in person","","Keep the ledger"]}]}`

	got, err := ParseLoreFactions(out)
	if err != nil {
		t.Fatalf("ParseLoreFactions: %v", err)
	}
	if len(got.Factions) != 1 {
		t.Fatalf("factions = %+v", got.Factions)
	}
	f := got.Factions[0]
	// An organisation keeps its article and its title case: "Ashen Circle" is a different
	// organisation on every screen it appears on.
	if f.Name != "The Ashen Circle" {
		t.Errorf("name = %q", f.Name)
	}
	if f.ShortTermGoal != "" {
		t.Errorf("short-term goal was invented: %q", f.ShortTermGoal)
	}
	if len(f.Tenets) != 3 {
		t.Errorf("tenets = %v, want the blank dropped", f.Tenets)
	}
}

func TestParseLoreFactionsRefusesADescriptionAsAName(t *testing.T) {
	out := `{"factions":[{"name":"a group of money-lenders who own most of the city debt",` +
		`"summary":"x","ideology":"","long_term_goal":"","short_term_goal":"","tenets":[]},` +
		`{"name":"unknown","summary":"y","ideology":"","long_term_goal":"","short_term_goal":"","tenets":[]}]}`

	got, err := ParseLoreFactions(out)
	if err != nil {
		t.Fatalf("ParseLoreFactions: %v", err)
	}
	if len(got.Factions) != 0 {
		t.Errorf("factions = %+v, want both refused", got.Factions)
	}
	if len(got.Rejected) != 2 {
		t.Errorf("rejected = %v", got.Rejected)
	}
}

func TestParseLoreRefusesNonsense(t *testing.T) {
	for _, out := range []string{"", "I could not read those notes.", `{"rules": }`} {
		if _, err := ParseLoreRules(out, testRuleKinds, testActionKinds(), "en"); err == nil {
			t.Errorf("ParseLoreRules(%q) succeeded, want an error", out)
		}
		if _, err := ParseLoreFactions(out); err == nil {
			t.Errorf("ParseLoreFactions(%q) succeeded, want an error", out)
		}
	}
}

// A truncated reply loses the tail of the array and keeps everything before it, which is the
// right shape of failure for a list of independent proposals.
func TestParseLoreRulesRepairsTruncation(t *testing.T) {
	out := `{"rules":[{"kind":"premise","text":"The crown is absent.","weight":5,"rider":null},` +
		`{"kind":"tone","text":"Debts outlive the peop`

	got, err := ParseLoreRules(out, testRuleKinds, testActionKinds(), "en")
	if err != nil {
		t.Fatalf("a truncated reply was not repaired: %v", err)
	}
	if len(got.Rules) != 1 || got.Rules[0].Text != "The crown is absent." {
		t.Errorf("rules = %+v", got.Rules)
	}
}

// The grammar is a string KoboldCpp either parses or silently discards. An empty alternation
// would discard it, and then nothing about the reply is constrained at all.
func TestBuildRulesGrammarEnumeratesTheVocabularies(t *testing.T) {
	g := BuildRulesGrammar(testRuleKinds, testActionKinds())
	for _, k := range testRuleKinds {
		if !strings.Contains(g, `"\"`+k+`\""`) {
			t.Errorf("grammar cannot emit rule kind %q", k)
		}
	}
	for _, k := range testActionKinds() {
		if !strings.Contains(g, `"\"`+k+`\""`) {
			t.Errorf("grammar cannot emit action kind %q", k)
		}
	}
	if strings.Contains(g, "ws ::=") {
		t.Error("the grammar grew a whitespace rule")
	}
	// A rider must be able to be absent, or every premise gets invented mechanics.
	if !strings.Contains(g, `rider ::= "null" |`) {
		t.Error("a rule can no longer decline to have mechanics")
	}
	for rest := g; ; {
		open := strings.Index(rest, "[")
		if open < 0 {
			break
		}
		rest = rest[open+1:]
		end := strings.Index(rest, "]")
		if end < 0 {
			t.Fatalf("unterminated character class: %q", rest)
		}
		if class := rest[:end]; strings.Contains(class, `\`) {
			t.Errorf("a backslash in a character class discards the whole grammar: [%s]", class)
		}
		rest = rest[end+1:]
	}
	// An empty vocabulary must still produce a parseable grammar.
	if empty := BuildRulesGrammar(nil, nil); strings.Contains(empty, "::= \n") {
		t.Error("an empty vocabulary produced an empty alternation")
	}
}

func itoa(n int) string {
	if n < 0 {
		return "-" + itoa(-n)
	}
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// Predicate.Matches returns true on its first line when Always is set and never looks at
// ActionKind or AnyTag, so `{always:true, action_kind:["cast"]}` reads as a rule about
// spellcasting and behaves as a flat modifier on every roll in the campaign.
//
// Measured against a real model, this is its commonest mistake by a distance — five of six
// riders across three runs — and nothing else catches it, because the shape is perfectly
// legal. A rider that named real conditions has said what it meant.
func TestParseLoreRulesClearsAlwaysWhenConditionsWereNamed(t *testing.T) {
	kind := testActionKinds()[0]
	out := `{"rules":[{"kind":"law","text":"Magic is chaotic.","weight":4,` +
		`"rider":{"when":{"always":true,"any_tag":[],"action_kind":["` + kind + `"]},` +
		`"apply":[{"slug":"chaotic","polarity":-1}],"on_miss":[],"on_partial":[],"on_full":[]}}]}`

	got, err := ParseLoreRules(out, testRuleKinds, testActionKinds(), "en")
	if err != nil {
		t.Fatalf("ParseLoreRules: %v", err)
	}
	r := got.Rules[0].Rider
	if r == nil {
		t.Fatal("the rider was dropped")
	}
	if r.When.Always {
		t.Error("always survived beside a real condition, so the rider fires on every roll")
	}
	if len(r.When.ActionKind) != 1 || r.When.ActionKind[0] != kind {
		t.Errorf("the condition the model meant was lost: %+v", r.When)
	}
	// And the rule must still be reachable: clearing Always cannot leave it unfireable.
	if !r.When.Matches(kind, map[string]bool{}) {
		t.Error("the rider no longer fires on the kind it names")
	}
	if r.When.Matches("some-other-kind", map[string]bool{}) {
		t.Error("the rider still fires on everything")
	}
	if GlobalModifier(r) {
		t.Error("a narrowed rider is still reported as global")
	}
}

// A rider that genuinely says "everything" keeps Always and is flagged rather than refused:
// a dying world really can be harder at everything, and that is the author's call to make.
func TestGlobalModifierFlagsATrulyGlobalRider(t *testing.T) {
	out := `{"rules":[{"kind":"tone","text":"The world is dying and everything is harder.","weight":5,` +
		`"rider":{"when":{"always":true,"any_tag":[],"action_kind":[]},` +
		`"apply":[{"slug":"dying-world","polarity":-1}],"on_miss":[],"on_partial":[],"on_full":[]}}]}`

	got, err := ParseLoreRules(out, testRuleKinds, testActionKinds(), "en")
	if err != nil {
		t.Fatalf("ParseLoreRules: %v", err)
	}
	r := got.Rules[0].Rider
	if r == nil || !r.When.Always {
		t.Fatalf("a deliberate global rider was refused: %+v", r)
	}
	if !GlobalModifier(r) {
		t.Error("a flat modifier on every roll was not flagged")
	}
	if s := RiderSummary(r); !strings.Contains(s, "EVERY roll") {
		t.Errorf("the summary does not say what it does: %q", s)
	}
}

// The summary is what makes review possible: nobody reads consequences out of
// `{"when":{"always":true},"apply":[{"slug":"chaos","polarity":-1}]}` at a glance.
func TestRiderSummaryReadsAsEnglish(t *testing.T) {
	kind := testActionKinds()[0]
	r := &rules.Rider{
		When:   rules.Predicate{ActionKind: []string{kind}},
		Apply:  []rules.Tag{{Slug: "chaotic", Polarity: -1}},
		OnMiss: []rules.TagOp{{Op: rules.OpAdd, Owner: rules.OwnerActor, Slug: "exhausted"}},
	}
	got := RiderSummary(r)
	for _, want := range []string{kind, "-1 chaotic", "on a miss", "actor exhausted"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary %q is missing %q", got, want)
		}
	}
	if RiderSummary(nil) != "" {
		t.Error("a rule with no mechanics got a summary")
	}
}

func TestParseLoreObjectives(t *testing.T) {
	out := `{"objectives":[` +
		`{"title":"recover the drowned ledger","detail":"The audit lands at midwinter.","next_step":"Ask the harbourmaster who dived last"},` +
		`{"title":"Recover the Drowned Ledger","detail":"dup","next_step":"dup"},` +
		`{"title":"a thing that somebody, somewhere, might conceivably want to do about it","detail":"x","next_step":"y"}]}`

	got, err := ParseLoreObjectives(out)
	if err != nil {
		t.Fatalf("ParseLoreObjectives: %v", err)
	}
	if len(got.Objectives) != 1 {
		t.Fatalf("objectives = %+v", got.Objectives)
	}
	o := got.Objectives[0]
	// Only the first letter is touched. Title-casing a phrase produces a headline, and this is
	// the player's own sentence about what they are doing.
	if o.Title != "Recover the drowned ledger" {
		t.Errorf("title = %q", o.Title)
	}
	if o.NextStep != "Ask the harbourmaster who dived last" {
		t.Errorf("next step = %q", o.NextStep)
	}
	// The third is a description of an objective rather than one, and the second is the first
	// again — a model asked for four handholds into one premise offers the same one twice.
	if len(got.Rejected) != 1 {
		t.Errorf("rejected = %v, want the description refused", got.Rejected)
	}
}

// The cap is smaller than the other two passes' because every open objective is rendered into
// the Narrator's prompt on every turn.
func TestParseLoreObjectivesCaps(t *testing.T) {
	var parts []string
	for i := 0; i < MaxObjectives+3; i++ {
		parts = append(parts, fmt.Sprintf(
			`{"title":"Objective number %d","detail":"d","next_step":"n"}`, i))
	}
	got, err := ParseLoreObjectives(`{"objectives":[` + strings.Join(parts, ",") + `]}`)
	if err != nil {
		t.Fatalf("ParseLoreObjectives: %v", err)
	}
	if len(got.Objectives) != MaxObjectives {
		t.Errorf("objectives = %d, want %d", len(got.Objectives), MaxObjectives)
	}
}

// The grammar's title class is a strict subset of what ProposedObjectiveTitle accepts, so a
// title the grammar can emit is a title the validator keeps. Letting the prose class through
// would mean generating objectives that are then silently thrown away.
func TestTheObjectiveGrammarCannotEmitATitleTheValidatorRefuses(t *testing.T) {
	for _, punctuation := range []string{",", ":", "(", ")", "?", "!", ";", "."} {
		if strings.Contains(objectiveTitleClass(), punctuation) {
			t.Errorf("the title class admits %q, which ProposedObjectiveTitle refuses", punctuation)
		}
	}
	if !strings.Contains(ObjectivesGrammar, `",\"next_step\":" prose`) {
		t.Error("next_step is no longer prose")
	}
	// No empty alternative anywhere: "" is the cheapest continuation after a key, and an
	// objective with no next step is the question having objectives was meant to answer.
	if strings.Contains(ObjectivesGrammar, `"\"\""`) {
		t.Error("the objectives grammar grew an empty alternative")
	}
}

// objectiveTitleClass returns the character class of the grammar's title rule.
func objectiveTitleClass() string {
	_, rest, ok := strings.Cut(ObjectivesGrammar, "title ::=")
	if !ok {
		return ""
	}
	line, _, _ := strings.Cut(rest, "\n")
	return line
}
