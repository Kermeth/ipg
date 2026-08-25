package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/kobold"
)

// ComposerGrammar constrains the filing of freeform notes into a character's named fields.
//
// Compact, no whitespace rule, following grammar.go — and following the reader, which measured
// the plot checker's spaced exception again over its own shape and found compact better on
// every axis. There is no list here at all, so the empty-array bias that exception exists for
// cannot apply.
//
// ONE key can be the empty string, and for twelve milestones every key could.
//
// The original rule was that notes saying nothing about someone's fears must have a way to say
// so, because an invented field reads as authored. What that missed is where the reading
// happens: nothing here is ever written. Every field lands in `CharacterCard.svelte`'s draft as
// a `current → proposed` row that the author ticks, so an invented detail is a suggestion in
// front of the person who would have had to write it anyway — while a blank field is a button
// that did nothing, which is the complaint that reversed this.
//
// The exception is `disposition_reason`, and it is an exception because `disposition` is
// MECHANICAL: it reaches rules.Request.Disposition and is banded to ±1 on every roll against
// that character. A model that invents how somebody feels about the player has invented a
// modifier, which is the argument that keeps a grant off a proposed item. So the number keeps
// its "0 unless the notes say" instruction, and the clause explaining it keeps the escape hatch
// that goes with it.
//
// Removing the alternative rather than asking in the prompt is the discipline AllowedMoves and
// StayHandle established, arriving at a string: `""` is the cheapest continuation straight
// after a key, and premise.go measured that bias eating whichever field came first, three runs
// out of three, in a shape with only two keys in it. It also CONTAINS the other half of that
// finding — telling a model it may leave a field empty makes it empty everything — because the
// one prompt line that still mentions "" now names a key where the grammar allows it, and there
// is nowhere for the bias to spread to.
//
// KEY ORDER IS TRUNCATION ORDER. This is the largest generation in the app, and a cut-off
// answer loses its tail. The short, high-value keys come first; `secrets` and `speech` come
// last because they are the two the app can most afford to lose. Unlike the chronicler — whose
// arrays at the end of a truncated answer take the title and the summary down with them — a
// truncated composition degrades field by field: closeJSON closes the object at the last
// complete value, and the missing keys unmarshal to empty strings.
//
// No double quote in the prose class, as everywhere else. Speech samples therefore come back
// without quotation marks, and the prompt says so. Escaping one into a character class is the
// exact shape of the silent-grammar-failure bug: KoboldCpp discards a grammar it cannot parse
// and generates completely unconstrained, with no error.
const ComposerGrammar = `root ::= "{\"name\":" prose ",\"persona\":" prose ",\"voice\":" prose ",\"long_term_goal\":" prose ",\"short_term_goal\":" prose ",\"disposition\":" disp ",\"disposition_reason\":" f ",\"appearance\":" prose ",\"manner\":" prose ",\"background\":" prose ",\"beliefs\":" prose ",\"fears\":" prose ",\"relationships\":" prose ",\"secrets\":" prose ",\"speech\":" prose "}"
f     ::= "\"\"" | prose
disp  ::= "-3" | "-2" | "-1" | "0" | "1" | "2" | "3"
prose ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""`

// composerMaxTokens is the ceiling on the longest generation in the app.
//
// The original note here recorded 6.7-8.8s and observed that the plan's 40-60s guess had been
// wrong because "it assumed fifteen keys meant fifteen filled fields, and a model told to use
// "" for anything the notes do not cover leaves a third to a half of them empty". That is now
// the measurement of the OLD behaviour, and the plan's assumption is the new one.
//
// MEASURED (TestLiveComposerFillRateAndCost), 26B Q4, three runs per arm, both halves of the
// "before" frozen — fields filled out of the thirteen prose keys:
//
//	sketch   arm      filled     per run
//	thin     full     13.0/13    16.8s
//	thin     sparse    4.3/13     5.5s
//	fuller   full     13.0/13    12.4s
//	fuller   sparse    6.0/13     9.0s
//
// So roughly double to triple the character for roughly double the wait, and a whole
// Structure-from-notes click — this plus the reader pass — goes from ~13-15s to ~20-25s.
// Note the inversion in the first column: the THIN sketch is now the slow one, because the less
// the notes say the more there is to invent. Under the old prompt it was the fast one, for the
// same reason read the other way.
//
// 900 stays, and the number that decides that is `repaired`: **0 of 12 runs** were truncated,
// so the ceiling is still not being approached even with every key filled. It exists so a model
// that decides to write an essay in `background` cannot hold the queue for minutes. Raising it
// would buy longer fields, not more of them — the defence against size is "one or two sentences
// per field" in the prompt. Watch this if the field list ever grows: key order is truncation
// order, and a truncated tail now loses real content rather than keys that were going to be ""
// anyway.
const composerMaxTokens = 900

// ComposerInput is what somebody wrote about a character, on its way to being filed.
type ComposerInput struct {
	NarrativeLang string
	// Name is what the editor already has, if anything. Offered so the model files the notes
	// for the right person rather than renaming them, and NAMED in the prompt rather than
	// referred to as "them": the "you" of the instructions and the "they" of the notes collide.
	Name string
	// Notes is the freeform description, already capped by the caller.
	Notes string
	// WantDisposition is false for the player character, who has no feelings toward themselves.
	// The keys stay in the grammar either way and are blanked after parsing — one grammar is
	// cheaper than two, and the few tokens it costs are not worth a second constant.
	WantDisposition bool
	// WantShortTerm is false for the player character, matching the reader: the player has a
	// long-term drive and nothing else, because a short-term objective is the current scene's
	// business and theirs to decide.
	WantShortTerm bool
}

// Composition is the notes filed into the fields a character actually has.
//
// Deliberately plain strings with no length cap applied: internal/agents does not import
// internal/store, so the caller trims with store.TrimField. The same split Import already uses.
type Composition struct {
	Name    string `json:"name"`
	Persona string `json:"persona"`
	Voice   string `json:"voice"`
	// The goals, if the notes state one.
	//
	// Asked for HERE as well as by the reader, because the reader only ever sees the eight card
	// fields and none of them is a want. Measured: notes ending "Wants the forge back" produced
	// a card with no trace of it and a reading with no goal — the ambition was lost between the
	// two agents, in a button whose whole promise is that nothing in the notes goes missing.
	// Where both agents answer, the composer wins: it read what the author actually wrote.
	LongTermGoal  string `json:"long_term_goal"`
	ShortTermGoal string `json:"short_term_goal"`
	// Disposition is how they feel about the player, -3 to 3. Zero means the notes did not say.
	Disposition       int    `json:"disposition"`
	DispositionReason string `json:"disposition_reason"`

	Appearance    string `json:"appearance"`
	Manner        string `json:"manner"`
	Background    string `json:"background"`
	Beliefs       string `json:"beliefs"`
	Fears         string `json:"fears"`
	Relationships string `json:"relationships"`
	Secrets       string `json:"secrets"`
	Speech        string `json:"speech"`

	// Raw is the model's unmodified reply, and Repaired says whether closeJSON had to rescue a
	// truncated one. Both exist for diagnosis, as they do on Chronicle: a pass that produced
	// half a character is the one worth looking at.
	Raw      string `json:"-"`
	Repaired bool   `json:"-"`
}

// CardFields returns pointers to the eight card fields in store.Card's column order, so a
// caller can trim and compare them without naming all eight a third time.
func (c *Composition) CardFields() []*string {
	return []*string{
		&c.Appearance, &c.Manner, &c.Background, &c.Beliefs,
		&c.Fears, &c.Relationships, &c.Secrets, &c.Speech,
	}
}

// Composer files freeform notes into the fields a character is made of.
//
// It only ever proposes. Everything it returns lands in an unsaved draft behind a per-field
// review, for the reason the reader's traits do: a model reading prose about a person will
// sometimes be confidently wrong, and a field nobody checked is a description of somebody who
// does not exist, handed to the Narrator every turn.
type Composer struct {
	client *kobold.Client
}

// NewComposer builds the agent.
func NewComposer(client *kobold.Client) *Composer { return &Composer{client: client} }

const composerSystem = `You are finishing a character for a tabletop roleplaying game from the notes their author started.

The notes are rough — a paragraph, a list, whatever the author had. Sort what is already there
into the right fields, and fill in the rest yourself.

Two rules matter more than the rest.

- EVERY field gets a real answer. Where the notes cover a field, use what they say. Where the
  notes are silent, invent something that follows from the rest of them — the same person,
  described further. Never contradict anything the notes do say, and never write a field that
  would fit anybody.
- One or two sentences per field. These are reference notes an agent reads every turn, not prose.

What goes where:
- "name": the character's name alone.
- "persona": one line summarising who they are, the way a cast list would.
- "voice": how they sound — pitch, pace, accent, volume. Not what they say.
- "long_term_goal": what they are ultimately after.
- "short_term_goal": what they are working on right now.
- "disposition": how they feel about the player character, -3 hostile to 3 devoted. This one is
  not yours to invent: use 0 unless the notes actually say. "disposition_reason": one short
  clause saying why, or "" when it is 0.
- "appearance": what someone sees looking at them.
- "manner": how they carry themselves and treat people.
- "background": where they came from and what happened to them.
- "beliefs": what they hold to be true or right.
- "fears": what they avoid, dread or will not do.
- "relationships": who they are tied to, and how.
- "secrets": something they keep hidden that none of the other fields would tell you.
- "speech": a sample line or two in their own words, written WITHOUT quotation marks.

Reply with JSON only.`

// Compose files the notes.
//
// One retry, showing the model its own bad output, then the call fails visibly — the reader's
// shape, and for the reader's reason: beyond that the author is better served by an error than
// by a third guess.
func (c *Composer) Compose(ctx context.Context, in ComposerInput) (Composition, error) {
	msgs := []kobold.Message{
		{Role: kobold.RoleSystem, Content: c.systemPrompt(in)},
		{Role: kobold.RoleUser, Content: in.userMessage()},
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		out, err := c.client.Chat(ctx, kobold.ChatRequest{
			Messages:  msgs,
			MaxTokens: composerMaxTokens,
			// Higher than the reader's 0.2, which is pure classification. Filing notes into
			// fields is composition and needs some room to phrase — but not enough to invent,
			// which is what the prompt is for.
			Temperature: 0.3,
			Grammar:     ComposerGrammar,
		})
		if err != nil {
			return Composition{}, err
		}
		composed, err := ParseComposition(out)
		if err == nil {
			if !in.WantDisposition {
				composed.Disposition, composed.DispositionReason = 0, ""
			}
			if !in.WantShortTerm {
				composed.ShortTermGoal = ""
			}
			return composed, nil
		}
		lastErr = err

		// Show the model its own bad output; a bare "try again" tends to reproduce it.
		msgs = append(msgs,
			kobold.Message{Role: kobold.RoleAssistant, Content: out},
			kobold.Message{Role: kobold.RoleUser, Content: "That was not valid. Reply with JSON only, in the required shape."},
		)
	}
	return Composition{}, apperr.New(apperr.CodeKoboldBadResponse,
		"character composition unusable after a retry: %v", lastErr)
}

func (c *Composer) systemPrompt(in ComposerInput) string {
	// Named, never "them". Three parties are in play here — these instructions, the author's
	// notes and the character — and a pronoun in a prompt like this attaches to whichever of
	// them the model read last.
	known := ""
	if who := strings.TrimSpace(in.Name); who != "" {
		known = section("Who these notes are about",
			who+`. Use this for "name" unless the notes give a fuller one.`)
	}

	// Phrased around the JSON key, never as a bare sentence. Measured on the reader: the terser
	// wording "Both goals are wanted." came back verbatim AS the goal, three runs out of three.
	// A line of instruction floating in a prompt reads as content.
	// Only ever about the two keys the grammar still lets go empty. Asking for `""` on
	// `short_term_goal` — which the old wording did — now contradicts a grammar that cannot
	// emit it, and a prompt asking for keys it cannot produce is what made the chronicler pad
	// until it hit its ceiling: 35s and 2360 characters against 12s and 830. The player's
	// short-term goal is generated and then discarded in Compose, which costs a few tokens and
	// keeps the two halves agreeing.
	disposition := `Fill in "disposition" and "disposition_reason" from the notes.`
	if !in.WantDisposition {
		disposition = `These notes are about the player's own character, who has no feelings toward themselves: use 0 for "disposition" and "" for "disposition_reason".`
	}

	return join(
		composerSystem,
		known,
		disposition,
		// The split matters: the keys are the parse contract and stay English, while every
		// value is read by a person and by the prose agents, and must not.
		"Write every value in "+LanguageName(in.NarrativeLang)+
			". Keep the JSON keys in English exactly as given.",
	)
}

func (in ComposerInput) userMessage() string {
	notes := strings.TrimSpace(in.Notes)
	if notes == "" {
		return "(nothing has been written about them)"
	}
	return notes
}

// ParseComposition decodes and validates a reply.
//
// Exported so the unit tests exercise the same validation the live path does. Treated as
// untrusted text every time: a grammar KoboldCpp cannot parse is discarded and generation
// proceeds completely unconstrained, with no error at all, so nothing here may assume the
// grammar held.
func ParseComposition(out string) (Composition, error) {
	text := extractJSON(out)

	var composed Composition
	if err := json.Unmarshal([]byte(text), &composed); err != nil {
		// The one agent besides the chronicler that needs this. Thirteen keys is the longest
		// generation here, so running into the ceiling is a real outcome rather than a
		// theoretical one — and closeJSON returns its input unchanged when there is nothing to
		// close, so a genuinely malformed reply fails below exactly as it would have.
		repaired := closeJSON(text)
		if repaired == text {
			return Composition{}, fmt.Errorf("decoding: %w", err)
		}
		if err := json.Unmarshal([]byte(repaired), &composed); err != nil {
			return Composition{}, fmt.Errorf("decoding: %w", err)
		}
		composed.Repaired = true
	}
	composed.Raw = out

	// ProposedName is the only thing between free text and a name, and it refuses descriptions
	// — which is what notes are full of. A refusal drops the name and keeps the rest: the
	// editor already has a name field the author can fill, and losing twelve good fields over
	// one bad one would be the wrong trade.
	composed.Name = ProposedName(composed.Name)

	composed.Persona = collapseLines(composed.Persona)
	composed.Voice = collapseLines(composed.Voice)
	composed.DispositionReason = collapseLines(composed.DispositionReason)
	// The reader's rule: a model asked what somebody wants, when the notes say nothing, answers
	// "none" rather than leaving the key empty.
	composed.LongTermGoal = cleanGoal(collapseLines(composed.LongTermGoal))
	composed.ShortTermGoal = cleanGoal(collapseLines(composed.ShortTermGoal))
	for _, f := range composed.CardFields() {
		*f = collapseLines(*f)
	}

	// The grammar bounds this. A discarded grammar does not.
	composed.Disposition = clamp(composed.Disposition, -3, 3)
	if composed.Disposition == 0 {
		composed.DispositionReason = ""
	}
	return composed, nil
}

// collapseLines trims a value and folds any whitespace run into one space.
//
// The grammar's prose class has no newline in it, so this cannot fire while the grammar holds.
// It fires when the grammar was silently discarded, which is the case every parser here is
// written for.
func collapseLines(s string) string { return strings.Join(strings.Fields(s), " ") }
