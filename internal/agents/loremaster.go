package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/kobold"
	"ipg/internal/rules"
)

// The loremaster reads a world's notes and proposes the canon in them.
//
// TWO passes, not one. World rules with their mechanical riders and factions with their
// tenets are both list-shaped and both long, and one grammar emitting them together is the
// chronicler's truncation failure with twice as much to lose — whichever array came second
// would be the one that vanished. They share a prompt preamble and a queue slot instead.
//
// This is the only agent allowed to propose a RIDER, and that is the dangerous part of it.
// Everywhere else in this codebase a model is refused mechanical authority on purpose: a
// proposed item arrives with no grant, because a model that decides an item is worth +1 has
// decided the difficulty of every future roll. A world rider is broader still — it applies to
// every matching roll for the rest of the campaign. Three things make it survivable:
//
//  1. Every closed vocabulary is ENUMERATED INTO THE GRAMMAR — action kinds, rule kinds,
//     owners, ops, polarity. A typo in an action kind used to save, show as active and never
//     fire once; here it is unemittable rather than merely discouraged.
//  2. An inert rider is DROPPED, and the prose rule kept. `store.validateRider` refuses one
//     outright, which for a batch of eight proposals would mean one bad rider losing the other
//     seven; and an author who sees a rule appear has no way to tell it does nothing.
//  3. Nothing is written without a tick, and every proposed modifier is shown as a signed
//     number beside the rule it belongs to. A rider nobody read is a rider nobody should accept.
//
// Labels and scopes are absent from both grammars, as everywhere: the catalog supplies them,
// in the campaign's language, so the model never picks display text and never decides how long
// something lasts.

// LoreInput is a world's notes, on their way to becoming canon.
type LoreInput struct {
	NarrativeLang string
	// Name and Brief are the campaign, so the notes are read as being about this world rather
	// than as a generic setting document.
	Name  string
	Brief string
	// Notes is the freeform description, already capped by the caller.
	Notes string
	// Existing is the canon already authored, offered so a pass adds rather than restates.
	Existing []string
	// Vocabulary is the condition and trait slugs a rider may name. Riders match against the
	// tags actually in play, which are both.
	Vocabulary []string
	// RuleKinds and ActionKinds are enumerated into the grammar. They come from the store and
	// the engine rather than being copied here, because a second list is a list that drifts —
	// and the failure mode of drift is a rider that silently never fires.
	RuleKinds   []string
	ActionKinds []string
}

// MaxRules and MaxFactions cap one pass.
//
// A review panel nobody reads defeats the point of proposing rather than applying, and that
// matters more here than for a character's traits: these rows carry arithmetic. Eight rules is
// already a denser world than most campaigns run with.
const (
	MaxRules       = 8
	MaxFactions    = 6
	MaxTenets      = 4
	MaxRiderEffect = 3
	// MaxObjectives is the smallest of the three caps on purpose. Rules and factions describe
	// a world and a world can hold a lot of both; objectives are what ONE person is working on,
	// and `ObjectiveBlock` renders every open one into the Narrator's prompt on every turn. Six
	// wants is not a character with direction, it is a character with none.
	MaxObjectives = 4
)

// loreMaxTokens bounds each pass.
//
// Measured on a 26B Q4: see loremaster_live_test.go. Rules are the longer of the two passes,
// since a rule with a full rider is four nested lists.
const loreMaxTokens = 1100

// ProposedRule is one world rule the notes imply, with its mechanical arm if it has one.
type ProposedRule struct {
	Kind   string       `json:"kind"`
	Text   string       `json:"text"`
	Weight int          `json:"weight"`
	Rider  *rules.Rider `json:"rider,omitempty"`
	// RiderDropped says the model proposed mechanics that could not fire and they were
	// discarded, leaving the prose. Surfaced rather than swallowed: an author who asked for a
	// rule about magic and got flavour needs to know which half went missing.
	RiderDropped bool `json:"-"`
}

// ProposedFaction is one organisation the notes describe.
type ProposedFaction struct {
	Name          string   `json:"name"`
	Summary       string   `json:"summary"`
	Ideology      string   `json:"ideology"`
	LongTermGoal  string   `json:"long_term_goal"`
	ShortTermGoal string   `json:"short_term_goal"`
	Tenets        []string `json:"tenets"`
}

// ProposedObjective is something for the player to be working on.
//
// No progress, no status and no place. Progress and status are where an objective IS, and a
// proposal is one that has not been accepted yet, let alone worked on — `CreateObjective`
// starts every objective active and at nothing, which is the only honest answer. A place would
// have to resolve against the map, and this agent is never shown one: the cartographer's pass
// and this one do not see each other, so a place name here would be free text pointing at a
// row that may not exist.
type ProposedObjective struct {
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	NextStep string `json:"next_step"`
}

// Lore is what a pass made of the notes, after validation.
type Lore struct {
	Rules      []ProposedRule      `json:"rules"`
	Factions   []ProposedFaction   `json:"factions"`
	Objectives []ProposedObjective `json:"objectives"`
	// Arc is the campaign's spine, from the fourth pass. Its zero value is a campaign with no
	// spine, which is what every campaign had before this existed and what one whose author
	// never presses the button goes on having.
	Arc ProposedArc `json:"arc"`
	// Raw is the model's unmodified reply and Rejected records what was thrown away, for the
	// reason Chronicle carries both: a pass that produced nothing is the one worth diagnosing.
	Raw      string   `json:"-"`
	Rejected []string `json:"-"`
}

// ProposedArc is what the campaign is about, and the stages it moves through.
type ProposedArc struct {
	Title   string             `json:"title"`
	Premise string             `json:"premise"`
	Stages  []ProposedArcStage `json:"stages"`
}

// ProposedArcStage is one stretch of the campaign.
//
// It has no clock and no ladder, and that absence is the design rather than an omission:
// `objectives` and `threats` already are an intention with a ladder, and a stage's intent NAMES
// them instead of restating them.
type ProposedArcStage struct {
	Intent   string `json:"intent"`
	EndsWhen string `json:"ends_when"`
}

// Empty reports an arc with nothing usable in it.
func (a ProposedArc) Empty() bool {
	return strings.TrimSpace(a.Premise) == "" && len(a.Stages) == 0
}

// MaxArcStages caps the spine.
//
// Five, which is larger than every other cap here and deliberately so: this is the only list in
// the app measured in SCENES rather than in prompt tokens, and only the CURRENT stage ever
// reaches a prompt. What bounds it is legibility to the person editing it, not budget.
const MaxArcStages = 5

// ArcGrammar constrains the spine to a premise and its stages.
//
// SPACED at the array boundary, this file's twice-measured exception and the planner's: compact,
// the cheapest continuation straight after `[` is `]`, and an arc with no stages is a spine that
// says nothing — which is exactly the shape the empty-list bias produces.
//
// `title` comes FIRST here, unlike premise.go where it had to come last. The two are not in
// conflict: there a title had to be generated after the brief it compresses, and here the title
// is generated before a premise it does not compress — this is a NAME for a shape the notes
// already describe, and the notes are in front of the model either way.
const ArcGrammar = `root  ::= "{" ws ""arc":" ws arc ws "}"
arc   ::= "{" ws ""title":" ws title "," ws ""premise":" ws prose "," ws ""stages":" ws stages ws "}"
stages ::= "[" ws (stage (ws "," ws stage)*)? ws "]"
stage ::= "{" ws ""intent":" ws prose "," ws ""ends_when":" ws prose ws "}"
title ::= """ [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 'áéíóúüñÁÉÍÓÚÜÑ-]* """
prose ::= """ [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* """
ws    ::= [ 	
]*`

// Loremaster turns a written world into canon to propose.
type Loremaster struct {
	client *kobold.Client
}

// NewLoremaster builds the agent.
func NewLoremaster(client *kobold.Client) *Loremaster { return &Loremaster{client: client} }

// BuildRulesGrammar enumerates every closed vocabulary a rule can name.
//
// Built rather than written out, following buildSkillCheckGrammar: the rule kinds belong to
// the store and the action kinds to the engine, and a copy here would be a second list to keep
// in step. `rider` can be null, which matters — a premise or a tone is pure flavour, and a
// grammar that forced a rider onto one would get an invented modifier every time.
//
// The SECOND grammar in this app allowed whitespace, and the plot checker's reason exactly:
// straight after `[` the cheapest continuation is `]`, and compact, this pass answered
// `{"rules":[]}` — a full page of world notes producing no canon at all. Measured on a 26B Q4,
// three runs per arm: **compact 0, 0, 0 rules** (and 392ms, 407ms once the prompt was cached,
// which is what an instant refusal looks like from behind a stopwatch) against **8, 8, 8 with
// `ws` at the array boundary**. Two things about the shape are load-bearing. It is the ARRAY
// boundary only — spacing every field of every rule as well measured 8, 7, 8 and no faster, so
// it buys nothing for tokens that are not free. And a grammar is still needed: dropped
// entirely, three runs out of three came back unparseable, `apply` as a string and
// `on_partial` as an object, which is the invisible failure the enumerated vocabularies exist
// to prevent.
//
// The other two passes stay compact and are fine on the same model, which is what says this is
// about the SIZE of the shape after the bracket rather than about the bracket: a faction is six
// flat fields, a rule is four nested lists with a rider hanging off it.
func BuildRulesGrammar(ruleKinds, actionKinds []string) string {
	return `root  ::= "{" ws "\"rules\":" ws "[" ws (rule (ws "," ws rule)*)? ws "]" ws "}"
rule  ::= "{\"kind\":" kind ",\"text\":" prose ",\"weight\":" weight ",\"rider\":" rider "}"
kind  ::= ` + quotedAlt(ruleKinds) + `
weight::= "1" | "2" | "3" | "4" | "5"
rider ::= "null" | "{\"when\":" when ",\"apply\":" mods ",\"on_miss\":" ops ",\"on_partial\":" ops ",\"on_full\":" ops "}"
when  ::= "{\"always\":" bool ",\"any_tag\":" slugs ",\"action_kind\":[" (akind ("," akind)*)? "]}"
akind ::= ` + quotedAlt(actionKinds) + `
mods  ::= "[" (mod ("," mod)*)? "]"
mod   ::= "{\"slug\":" slug ",\"polarity\":" pol "}"
ops   ::= "[" (op ("," op)*)? "]"
op    ::= "{\"op\":" opkind ",\"owner\":" owner ",\"slug\":" slug ",\"polarity\":" pol "}"
opkind::= "\"add\"" | "\"remove\""
owner ::= "\"actor\"" | "\"target\"" | "\"scene\""
slugs ::= "[" (slug ("," slug)*)? "]"
bool  ::= "true" | "false"
pol   ::= "-1" | "1"
slug  ::= "\"" [a-z0-9-]+ "\""
prose ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""
ws    ::= [ 	
]*`
}

// FactionsGrammar constrains the second pass. No standing and no goal status: standing is
// AUTHORED and reaches the dice verbatim rather than banded like a disposition, so its size is
// a statement the player makes, not one a model guesses at.
//
// No empty alternative on any field, and the GOALS are the reason. `g ::= "\"\"" | prose`
// used to cover ideology and both goals, and `""` is the cheapest continuation straight after
// a key — the bias premise.go measured eating whichever field came first 3/3, and that
// composer.go removed from its grammar rather than arguing with in words. Here it is worse
// than a thin card: `tickTargets` SKIPS a faction whose goals are both empty, so an empty goal
// is a faction that can never act, in a world whose only off-screen motion is AdvanceWorld
// walking exactly this list. The prompt line inviting "" went with it, for the other half of
// premise.go's finding — telling a model it may leave a field empty empties everything.
const FactionsGrammar = `root ::= "{\"factions\":[" (f ("," f)*)? "]}"
f    ::= "{\"name\":" prose ",\"summary\":" prose ",\"ideology\":" prose ",\"long_term_goal\":" prose ",\"short_term_goal\":" prose ",\"tenets\":[" (prose ("," prose)*)? "]}"
prose ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""`

// ObjectivesGrammar constrains the third pass.
//
// "title" has a class of its own, narrower than prose, and it is the grammar doing what a
// grammar is for here rather than a stylistic choice: every title goes through
// ProposedObjectiveTitle, which REFUSES commas, colons, quotes, brackets and slashes on the
// reasoning that a model using them wrote around the answer instead of writing it. Letting
// prose through would mean proposing titles the validator then throws away — a pass that
// silently returns fewer objectives than it generated. The class here is a strict subset of
// what that function accepts, so what the grammar can emit, the validator can keep.
//
// No empty alternative anywhere, for FactionsGrammar's reason. An objective with no title is
// not an objective, and one with no next step is the "what do I do now" that having objectives
// at all was supposed to answer.
const ObjectivesGrammar = `root  ::= "{\"objectives\":[" (o ("," o)*)? "]}"
o     ::= "{\"title\":" title ",\"detail\":" prose ",\"next_step\":" prose "}"
title ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 'áéíóúüñÁÉÍÓÚÜÑ-]* "\""
prose ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""`

// quotedAlt renders a vocabulary as a GBNF alternation of quoted literals.
func quotedAlt(vals []string) string {
	if len(vals) == 0 {
		// An empty alternation is a grammar KoboldCpp cannot parse, and an unparseable grammar
		// is discarded SILENTLY — the whole reply would come back unconstrained. A literal that
		// nothing matches fails loudly in parsing instead.
		return `"\"\""`
	}
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		out = append(out, `"\"`+v+`\""`)
	}
	return strings.Join(out, " | ")
}

const loreSystem = `You are reading an author's notes about the world of a tabletop roleplaying game, and turning them into the game's canon.

Canon is a short list of standing truths, not a retelling. Each entry is one sentence the game
will be reminded of on every single turn, so it has to earn its place.

Rules for the entries:
- Stated as fact about the world. Not advice, not "the GM should".
- Do not restate canon that already exists.

Reply with JSON only.`

const loreRulesTask = `Produce "rules": the standing truths of this world.

- "kind" says what sort of truth it is.
- "text" is the sentence itself.
- "weight" is 1 to 5, how much it matters. Reserve 5 for what the world cannot be described
  without.
- "rider" is the mechanical arm, and is null for most rules. Give one ONLY when the notes say
  something that plainly changes how an action turns out — "magic is chaotic and every spell
  risks backfiring" does; "the crown has been absent for nine years" does not.

Inside a rider:
- "when" says when it fires, and every part of it must be true AT ONCE. "action_kind" lists
  the kinds of action it applies to. "any_tag" narrows it further to people already under one
  of those conditions — leave it EMPTY unless the rule is specifically about such a person,
  because a rule about all spellcasting stops applying to most of it the moment you add one.
- "always" means every roll in the campaign, of every kind, forever. Almost nothing is that.
  Use "action_kind" instead.
- A rider that names no condition at all can never fire, and will be discarded.
- "apply" is what it does to the roll: a named factor at +1 if it helps the person acting, -1
  if it hinders them. Name the factor after the thing in the fiction that causes it.
- "on_miss", "on_partial" and "on_full" are what it leaves behind at each outcome, on the
  "actor", on their "target", or on the "scene". They should differ — that is what makes them
  consequences of the roll rather than of the action.
- Keep it small. One factor and one consequence is a rule; six is a subsystem.

- Write what the notes SAY. Do not invent laws or history the author did not write. That
  licence belongs to the factions pass, where a wrong guess is a sentence the author retypes
  rather than a modifier on every roll for the rest of the campaign.
- One sentence each. Four or five good entries beat a dozen thin ones. An empty list is a fine
  answer.
- The action kinds are a fixed list and they mean what they say. A rule about money, debts or
  reputation is not a rule about attacking.`

const loreFactionsTask = `Produce "factions": the organisations of this world.

Name the ones the notes name, and NAME THE ONES THE NOTES IMPLY. Notes saying "four reigns
compete for the relics" describe four organisations without naming one of them; give each a
name, a creed, and something it is doing about what it wants. Inventing is the job here, and
it is not the job in the rules pass: a faction carries no mechanics, so a wrong guess is a
sentence the author retypes, while a wrong law is a modifier on every roll for the rest of the
campaign. A faction left unnamed is nobody — it wants nothing and does nothing while the story
runs.

- "name" is what people call them.
- "summary" is one line on who they are.
- "ideology" is what they believe, in their own terms.
- "long_term_goal" is what they are ultimately after, and "short_term_goal" what they are
  doing about it now. Every faction is after something; say what, even where the notes only
  imply it.
- "tenets" are the few short articles of their code — the lines a member would quote.

Only organisations. A place is not a faction, and neither is one person.`

const loreObjectivesTask = `Produce "objectives": the things a player character could set out to do in this world.

These are not the world's plans — those are the factions'. These are handholds INTO the world:
the errands, debts, hunts and rivalries the notes leave lying around for somebody to pick up.
Read what the notes make possible and say what a person could go and do about it. Inventing is
the job, as it is for factions.

- "title" is the objective in a short phrase, as the player would say it: "Recover the drowned
  ledger", "Buy back the family forge". No punctuation beyond an apostrophe or a hyphen.
- "detail" is one line on why it matters and what stands in the way.
- "next_step" is the concrete thing to do FIRST — somewhere to go, somebody to ask. Not the
  whole plan, the first move in it.

Each one must be something a person could finish. "Become powerful" is a mood; "Recover the
relic in the drowned temple" is an objective. Three or four is plenty.`

const loreArcTask = `Produce "arc": the shape of the campaign these notes describe.

This is the spine — what the whole thing is about, and the few stretches it moves through on
the way. It is not a plot and not a script: the player will get where they are going their own
way, and half of what happens will be something nobody wrote down.

- "title" is what to call this story, in a few words.
- "premise" is one paragraph: what is at stake in this world and why it will not stay as it is.
- "stages" are three to five stretches, in order. Each has an "intent" — one sentence on what
  that stretch of the campaign is FOR — and an "ends_when": one sentence on what would move the
  story past it.

A stage says what is happening at that point in the story, not what the player must do. Do not
give any stage a number, a count, or a measure of progress: the things that carry a stage are
the objectives and threats named in it, and those keep their own score.

Inventing is the job here, as it is for factions.`

// ReadArc proposes the campaign's spine.
//
// A FOURTH pass rather than a fourth array, for the reason there are already three: a list-shaped
// thing appended to a grammar that has one is the thing that vanishes when an answer truncates.
// It shares the queue slot with the other three, so the button costs one more generation and no
// more contention.
//
// It reads the world's notes, which is the same document the other three read, because a spine
// is what a world is FOR — the notes saying what the world is are the notes saying where it is
// going. That is `loreObjectivesTask`'s argument one level up.
func (l *Loremaster) ReadArc(ctx context.Context, in LoreInput) (Lore, error) {
	return l.pass(ctx, in, loreArcTask, ArcGrammar, ParseLoreArc)
}

// ParseLoreArc decodes and validates the spine.
//
// Exported so the unit tests exercise the live path's own validation, and everything is checked
// as though no grammar had been applied — a grammar KoboldCpp cannot parse is discarded with no
// error and generation continues completely unconstrained.
func ParseLoreArc(out string) (Lore, error) {
	var raw Lore
	text := extractJSON(out)
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		repaired := closeJSON(text)
		if repaired == text {
			return Lore{}, fmt.Errorf("decoding: %w", err)
		}
		if err := json.Unmarshal([]byte(repaired), &raw); err != nil {
			return Lore{}, fmt.Errorf("decoding: %w", err)
		}
	}

	lore := Lore{Raw: out}
	arc := ProposedArc{
		Title:   collapseLines(raw.Arc.Title),
		Premise: collapseLines(raw.Arc.Premise),
	}
	for _, stage := range raw.Arc.Stages {
		intent := collapseLines(stage.Intent)
		if intent == "" {
			lore.Rejected = append(lore.Rejected, "a stage with no intent")
			continue
		}
		arc.Stages = append(arc.Stages, ProposedArcStage{
			Intent: intent, EndsWhen: collapseLines(stage.EndsWhen),
		})
		if len(arc.Stages) == MaxArcStages {
			break
		}
	}

	// A spine with no stages is not a spine. Refused rather than returned empty, so the caller
	// logs it against the agent instead of writing an arc the planner can never read a current
	// stage from — which is indistinguishable from the campaign simply not having one.
	if len(arc.Stages) == 0 {
		return Lore{}, fmt.Errorf("the arc has no stages")
	}
	lore.Arc = arc
	return lore, nil
}

// ReadRules proposes the world's standing truths, with mechanics where the notes imply them.
func (l *Loremaster) ReadRules(ctx context.Context, in LoreInput) (Lore, error) {
	grammar := BuildRulesGrammar(in.RuleKinds, in.ActionKinds)
	return l.pass(ctx, in, loreRulesTask, grammar, func(out string) (Lore, error) {
		return ParseLoreRules(out, in.RuleKinds, in.ActionKinds, in.NarrativeLang)
	})
}

// ReadFactions proposes the organisations in the notes.
func (l *Loremaster) ReadFactions(ctx context.Context, in LoreInput) (Lore, error) {
	return l.pass(ctx, in, loreFactionsTask, FactionsGrammar, ParseLoreFactions)
}

// ReadObjectives proposes what a player could go and do about this world.
//
// A third pass rather than a third array on the second one, for the reason there are two
// already: the chronicler's arrays are last in its root rule and a truncated answer loses them
// whole, and two list-shaped things in one grammar means whichever came second is the one that
// vanishes. Three passes is three generations in the one queue slot, which is what the button
// costs.
func (l *Loremaster) ReadObjectives(ctx context.Context, in LoreInput) (Lore, error) {
	return l.pass(ctx, in, loreObjectivesTask, ObjectivesGrammar, ParseLoreObjectives)
}

// pass runs one generation, with the reader's retry: show the model its own bad output once,
// then fail visibly rather than guess a third time.
func (l *Loremaster) pass(
	ctx context.Context, in LoreInput, task, grammar string,
	parse func(string) (Lore, error),
) (Lore, error) {
	msgs := []kobold.Message{
		{Role: kobold.RoleSystem, Content: l.systemPrompt(in, task)},
		{Role: kobold.RoleUser, Content: in.userMessage()},
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		out, err := l.client.Chat(ctx, kobold.ChatRequest{
			Messages:  msgs,
			MaxTokens: loreMaxTokens,
			// Low, like the reader and the composer. Deciding what a document already says is
			// classification; two runs over the same notes should not disagree about the world.
			Temperature: 0.25,
			Grammar:     grammar,
		})
		if err != nil {
			return Lore{}, err
		}
		lore, err := parse(out)
		if err == nil {
			return lore, nil
		}
		lastErr = err
		msgs = append(msgs,
			kobold.Message{Role: kobold.RoleAssistant, Content: out},
			kobold.Message{Role: kobold.RoleUser, Content: "That was not valid. Reply with JSON only, in the required shape."},
		)
	}
	return Lore{}, apperr.New(apperr.CodeKoboldBadResponse, "world reading unusable after a retry: %v", lastErr)
}

func (l *Loremaster) systemPrompt(in LoreInput, task string) string {
	return join(
		loreSystem,
		section("The campaign", strings.TrimSpace(in.Name+"\n"+in.Brief)),
		section("Canon already written", strings.Join(in.Existing, "\n")),
		section("Conditions the rules already know", strings.Join(in.Vocabulary, ", ")),
		task,
		// The same split the reader makes: slugs are the mechanics key and stay English, and
		// everything a person reads must not.
		"Write every \"text\", name and description in "+LanguageName(in.NarrativeLang)+
			". Keep every \"slug\", \"kind\", \"owner\" and \"op\" in lowercase English.",
	)
}

func (in LoreInput) userMessage() string {
	notes := strings.TrimSpace(in.Notes)
	if notes == "" {
		return "(nothing has been written about this world)"
	}
	return notes
}

// ParseLoreRules decodes and validates the rules pass.
//
// Exported so the unit tests exercise the live path's own validation. Everything is checked as
// though no grammar had been applied, because a grammar KoboldCpp cannot parse is discarded
// with no error and generation continues completely unconstrained.
func ParseLoreRules(out string, ruleKinds, actionKinds []string, lang string) (Lore, error) {
	var raw Lore
	text := extractJSON(out)
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		repaired := closeJSON(text)
		if repaired == text {
			return Lore{}, fmt.Errorf("decoding: %w", err)
		}
		if err := json.Unmarshal([]byte(repaired), &raw); err != nil {
			return Lore{}, fmt.Errorf("decoding: %w", err)
		}
	}

	lore := Lore{Raw: out}
	kinds := lowerSet(ruleKinds)
	actions := lowerSet(actionKinds)
	known := lowerSet(nil)

	for _, r := range raw.Rules {
		kind := strings.ToLower(strings.TrimSpace(r.Kind))
		text := collapseLines(r.Text)
		switch {
		case text == "":
			continue
		case !kinds[kind]:
			lore.Rejected = append(lore.Rejected, "unknown rule kind "+r.Kind)
			continue
		case known[strings.ToLower(text)]:
			continue
		}
		known[strings.ToLower(text)] = true

		out := ProposedRule{Kind: kind, Text: text, Weight: clamp(r.Weight, 1, 5)}
		if r.Rider != nil {
			rider, why := normalizeRider(*r.Rider, actions, lang)
			if rider == nil {
				// The prose survives. A rule whose mechanics were nonsense is still a true
				// thing about the world, and refusing the whole entry would lose the sentence
				// the author actually wrote.
				out.RiderDropped = true
				lore.Rejected = append(lore.Rejected, why+" — kept the rule, dropped the mechanics")
			}
			out.Rider = rider
		}
		lore.Rules = append(lore.Rules, out)
		if len(lore.Rules) == MaxRules {
			break
		}
	}
	return lore, nil
}

// normalizeRider validates a proposed rider, returning nil and a reason when it cannot stand.
//
// The catalog overrules the model on every tag it knows, exactly as it does for a skill
// check's consequences: the model picks a slug, and polarity, scope and label come from
// internal/rules. What it decides here is WHICH tag, never what that tag means.
func normalizeRider(in rules.Rider, actions map[string]bool, lang string) (*rules.Rider, string) {
	out := rules.Rider{When: rules.Predicate{Always: in.When.Always}}

	for _, k := range in.When.ActionKind {
		k = strings.ToLower(strings.TrimSpace(k))
		// Unemittable under the grammar; reachable when the grammar was discarded. A kind the
		// engine does not match is the invisible no-op this whole vocabulary exists to prevent.
		if actions[k] && !containsString(out.When.ActionKind, k) {
			out.When.ActionKind = append(out.When.ActionKind, k)
		}
	}
	for _, s := range in.When.AnyTag {
		if slug := rules.NormalizeSlug(s); slug != "" && !isPlaceholderSlug(slug) &&
			!containsString(out.When.AnyTag, slug) {
			out.When.AnyTag = append(out.When.AnyTag, slug)
		}
	}

	for _, t := range in.Apply {
		slug := rules.NormalizeSlug(t.Slug)
		if slug == "" || isPlaceholderSlug(slug) || t.Polarity != 1 && t.Polarity != -1 {
			continue
		}
		mod := rules.Tag{Slug: slug, Polarity: t.Polarity, Scope: rules.ScopeExchange}
		// A known slug takes the catalog's polarity and its label in the campaign's language.
		// An invented one keeps the proposed polarity and is labelled by its own slug, which is
		// the same bargain rules.Normalize strikes everywhere else.
		if c, ok := rules.Canonical(slug); ok {
			mod.Polarity = c.Polarity
			mod.Label = rules.CanonicalLabel(slug, lang)
		} else {
			mod.Label = slug
		}
		out.Apply = append(out.Apply, mod)
		if len(out.Apply) == MaxRiderEffect {
			break
		}
	}

	bands := []struct {
		in  []rules.TagOp
		out *[]rules.TagOp
	}{
		{in.OnMiss, &out.OnMiss}, {in.OnPartial, &out.OnPartial}, {in.OnFull, &out.OnFull},
	}
	for _, b := range bands {
		for _, op := range b.in {
			slug := rules.NormalizeSlug(op.Slug)
			if slug == "" || isPlaceholderSlug(slug) {
				continue
			}
			switch op.Owner {
			case rules.OwnerActor, rules.OwnerTarget, rules.OwnerScene:
			default:
				continue
			}
			if op.Op != rules.OpAdd && op.Op != rules.OpRemove {
				continue
			}
			op.Slug = slug
			if op.Polarity != 1 && op.Polarity != -1 {
				op.Polarity = -1
			}
			// The catalog decides what the tag means and how long it lasts. Scope especially:
			// a model choosing lifetimes is how a missed roll ends up writing something
			// permanent.
			norm := rules.NormalizeOp(op, lang)
			if !norm.Valid() {
				continue
			}
			*b.out = append(*b.out, norm)
			if len(*b.out) == MaxRiderEffect {
				break
			}
		}
	}

	// ALWAYS SHORT-CIRCUITS EVERYTHING, and that is the single most dangerous thing in this
	// file. Predicate.Matches returns true on the first line when Always is set, so it never
	// looks at ActionKind or AnyTag at all: `{always:true, action_kind:["cast"]}` reads as a
	// rule about spellcasting and behaves as a flat modifier on every roll in the campaign.
	//
	// Measured — it is the model's commonest mistake by a distance, appearing in five of six
	// riders across three runs, and no validation catches it because the shape is legal. A
	// rider that names real conditions has told us what it meant; `always` beside them is
	// noise, so the conditions win and the flag is cleared.
	if out.When.Always && (len(out.When.ActionKind) > 0 || len(out.When.AnyTag) > 0) {
		out.When.Always = false
	}

	// The two failures store.validateRider refuses at the door. Caught here instead so one bad
	// rider in a batch of eight cannot take the other seven down with it — and because an
	// author who watches a rule appear has no way of telling that it does nothing.
	if !out.When.Always && len(out.When.AnyTag) == 0 && len(out.When.ActionKind) == 0 {
		return nil, "a rider with no conditions would never fire"
	}
	if len(out.Apply) == 0 && len(out.OnMiss) == 0 && len(out.OnPartial) == 0 && len(out.OnFull) == 0 {
		return nil, "a rider with no effects would do nothing"
	}
	return &out, ""
}

// GlobalModifier reports a rider that puts a flat modifier on EVERY roll in the campaign.
//
// Measured, first run against a real model: "the dead cannot be brought back to life" came
// back as always-true with apply -1, which is not a rule about necromancy — it is a permanent
// -1 on every roll anyone ever makes, and it is structurally valid, so nothing else here
// catches it. The shape is legitimate when a person chooses it deliberately (a dying world
// really can be harder at everything), so it is flagged rather than refused; the review says
// so in words, and the author decides.
//
// By the time this is asked, normalizeRider has already cleared Always on any rider that also
// named a condition — so a rider still carrying it is one that genuinely says "everything".
func GlobalModifier(r *rules.Rider) bool {
	return r != nil && r.When.Always && len(r.Apply) > 0
}

// RiderSummary describes in plain words what a rider will do, for the review panel.
//
// A proposal nobody can check is a proposal nobody should accept — the reader's rule, and it
// bites harder here, because "when: {always:true}, apply:[{chaos,-1}]" is not something an
// author reads the consequences of at a glance.
func RiderSummary(r *rules.Rider) string {
	if r == nil {
		return ""
	}
	var when string
	switch {
	case len(r.When.ActionKind) > 0 && len(r.When.AnyTag) > 0:
		when = "on " + strings.Join(r.When.ActionKind, "/") +
			" rolls, and only against " + strings.Join(r.When.AnyTag, "/")
	case len(r.When.ActionKind) > 0:
		when = "on " + strings.Join(r.When.ActionKind, "/") + " rolls"
	case len(r.When.AnyTag) > 0:
		when = "when " + strings.Join(r.When.AnyTag, "/") + " is in play"
	default:
		when = "on EVERY roll in the campaign"
	}

	parts := []string{}
	for _, m := range r.Apply {
		parts = append(parts, signed(m.Polarity)+" "+m.Slug)
	}
	for _, b := range []struct {
		name string
		ops  []rules.TagOp
	}{{"on a miss", r.OnMiss}, {"on a partial", r.OnPartial}, {"on a success", r.OnFull}} {
		for _, op := range b.ops {
			verb := "gives"
			if op.Op == rules.OpRemove {
				verb = "clears"
			}
			parts = append(parts, b.name+", "+verb+" "+op.Owner+" "+op.Slug)
		}
	}
	if len(parts) == 0 {
		return when + ": nothing"
	}
	return when + ": " + strings.Join(parts, "; ")
}

func signed(n int) string {
	if n > 0 {
		return "+1"
	}
	return "-1"
}

// ParseLoreObjectives decodes and validates the objectives pass.
//
// The title is the gate, and it is the same gate the objective form uses: a title
// ProposedObjectiveTitle refuses is one ObjectiveService.Save would refuse too, so accepting
// it here would put a row in the review that cannot be created. Deduplicated on the title for
// the factions pass's reason — a model asked for four handholds into one premise will offer
// the same one twice under two phrasings.
func ParseLoreObjectives(out string) (Lore, error) {
	var raw Lore
	text := extractJSON(out)
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		repaired := closeJSON(text)
		if repaired == text {
			return Lore{}, fmt.Errorf("decoding: %w", err)
		}
		if err := json.Unmarshal([]byte(repaired), &raw); err != nil {
			return Lore{}, fmt.Errorf("decoding: %w", err)
		}
	}

	lore := Lore{Raw: out}
	seen := map[string]bool{}
	for _, o := range raw.Objectives {
		title := ProposedObjectiveTitle(o.Title)
		if title == "" {
			lore.Rejected = append(lore.Rejected, "not an objective: "+o.Title)
			continue
		}
		if seen[strings.ToLower(title)] {
			continue
		}
		seen[strings.ToLower(title)] = true

		lore.Objectives = append(lore.Objectives, ProposedObjective{
			Title:    title,
			Detail:   collapseLines(o.Detail),
			NextStep: collapseLines(o.NextStep),
		})
		if len(lore.Objectives) == MaxObjectives {
			break
		}
	}
	return lore, nil
}

// ParseLoreFactions decodes and validates the factions pass.
func ParseLoreFactions(out string) (Lore, error) {
	var raw Lore
	text := extractJSON(out)
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		repaired := closeJSON(text)
		if repaired == text {
			return Lore{}, fmt.Errorf("decoding: %w", err)
		}
		if err := json.Unmarshal([]byte(repaired), &raw); err != nil {
			return Lore{}, fmt.Errorf("decoding: %w", err)
		}
	}

	lore := Lore{Raw: out}
	seen := map[string]bool{}
	for _, f := range raw.Factions {
		name := ProposedFactionName(f.Name)
		if name == "" {
			lore.Rejected = append(lore.Rejected, "not a faction name: "+f.Name)
			continue
		}
		if seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true

		out := ProposedFaction{
			Name:          name,
			Summary:       collapseLines(f.Summary),
			Ideology:      collapseLines(f.Ideology),
			LongTermGoal:  cleanGoal(collapseLines(f.LongTermGoal)),
			ShortTermGoal: cleanGoal(collapseLines(f.ShortTermGoal)),
			Tenets:        []string{},
		}
		for _, t := range f.Tenets {
			if t = collapseLines(t); t != "" {
				out.Tenets = append(out.Tenets, t)
			}
			if len(out.Tenets) == MaxTenets {
				break
			}
		}
		lore.Factions = append(lore.Factions, out)
		if len(lore.Factions) == MaxFactions {
			break
		}
	}
	return lore, nil
}

func lowerSet(vals []string) map[string]bool {
	out := make(map[string]bool, len(vals))
	for _, v := range vals {
		out[strings.ToLower(strings.TrimSpace(v))] = true
	}
	return out
}

func containsString(haystack []string, needle string) bool {
	for _, h := range haystack {
		if h == needle {
			return true
		}
	}
	return false
}
