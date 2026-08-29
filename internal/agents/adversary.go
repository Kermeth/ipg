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

// AdversaryGrammar constrains giving a threat a body.
//
// TWO ARRAYS, EACH REQUIRING AT LEAST ONE ENTRY, and that is the whole design of this grammar.
// The first draft was one `traits` array with a `polarity` field per entry, which is the reader's
// shape, and against a real model it failed **3 of 6 runs** — not on malformed JSON but on a
// monster carrying nothing but strengths, which parseAdversary then refused and the retry failed
// to correct. That is this file's own empty-list bias arriving one level in: after `},` the
// cheapest continuation is `]`, so an array told to write the good things first and the bad
// things after reliably stops in between. Arguing with it in the prompt did not work, exactly as
// it did not work for `StayHandle` or `AllowedMoves` or `premise.go`. Requiring the second array
// to be non-empty makes a thing with no way to beat it **unemittable** rather than merely
// refused.
//
// MEASURED, 26B Q4, three fixtures — a creature, a person, and something not alive
// (adversary_live_test.go). One array with a polarity field: **3 failures in 6**, and ~17.4s a
// body when it worked. Two arrays with ways_in required: **0 in 6**, ~14.2s. With the prompt
// line added afterwards ("ONE that is really true beats two that are nearly true"): **0 in 12**,
// ~12.9s, and second-slot padding down from most runs to 2 of 12. It gets FASTER as it gets
// more reliable, which is the part worth noticing — polarity left the wire and nothing needs a
// retry, so the two effects compound.
//
// `polarity` is GONE as a field, which falls out of the same change and is worth its own note.
// The array an entry sits in says its sign, so the model no longer writes a number it was
// getting wrong anyway — and the catalog still overrules, so a known slug filed under the wrong
// heading is re-sorted in Go rather than believed. Fewer tokens and one less thing to validate.
//
// Compact otherwise, following the reader, which measured the plot checker's spaced exception
// again over its own shape and found compact better on every axis. The exception does not apply
// here for the reason above: the bias it exists to answer is now handled by the shape rather than
// by whitespace.
//
// `weakness` is a slug rather than a nested object, and that is the other half of the feature. It
// NAMES one of the entries in `ways_in` rather than describing a second thing, so the
// vulnerability cannot be prose the engine does not know about: whatever the model says here has
// to resolve to a tag that is actually on the character, or parseAdversary picks one that is.
//
// KEY ORDER IS TRUNCATION ORDER, as it is on the composer — and note `ways_in` comes BEFORE
// `weakness` and `how`, so the one thing that must survive a cut-off answer is written early.
const AdversaryGrammar = `root ::= "{\"persona\":" prose ",\"hard\":" hards ",\"ways_in\":" softs ",\"weakness\":" slug ",\"how\":" prose "}"
hards ::= "[" item ("," item)* "]"
softs ::= "[" item ("," item)* "]"
item  ::= "{\"slug\":" slug ",\"why\":" prose "}"
slug  ::= "\"" [a-z0-9-]+ "\""
prose ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""`

// How much of a character one threat becomes.
//
// Six all told against MaxProposals' eight, and the difference is that nothing reviews the
// automatic path: a reading is eight checkboxes in front of an author, while these land on a
// character the moment a clock fills, and every one is a permanent ±1 on every roll aimed at the
// thing for the rest of the campaign. Six is three or four strengths and one or two ways in,
// which is a monster; ten is a monster nobody can touch.
//
// Capped PER ARRAY rather than over the total, and that is not tidiness. A single cap of six
// applied to a body that led with seven strengths would drop every way in, silently
// reconstructing the exact unbeatable thing the grammar was rebuilt to make unemittable.
const (
	MaxAdversaryStrengths = 4
	MaxAdversaryWaysIn    = 2
	MaxAdversaryTraits    = MaxAdversaryStrengths + MaxAdversaryWaysIn
)

// adversaryMaxTokens bounds the generation.
//
// Larger than the reader's 450 because a persona and a "how" are prose where the reader returns
// only slugs and reasons, and smaller than the composer's 900 because there are four keys here
// rather than fifteen. This runs inside a scene close that already measures ~18s, so the budget
// is real: see openNextScene.
const adversaryMaxTokens = 600

// AdversaryInput is a threat on its way to becoming somebody the dice can touch.
type AdversaryInput struct {
	NarrativeLang string
	// Name and Detail are the threat exactly as it is stored — often authored by the player in
	// the World tab, sometimes proposed by the chronicler. This is the whole of what the app
	// knows about the thing before this call.
	Name   string
	Detail string
	// Canon is the budgeted world block, so a Serpent Lord in a campaign with no magic in it
	// comes back as a warlord with a snake on his banner rather than an actual serpent.
	Canon string
	// PlayerName is who this is coming for, named so the "how" can be written as advice about a
	// specific person rather than about "the party" in the abstract.
	PlayerName string
	// Vocabulary is rules.TraitSlugs() — the trait catalog, never the condition catalog, which
	// is ReaderInput.Vocabulary's rule and its reason: offering the referee's vocabulary here
	// would invite a permanent "wounded" on something that could then never be hurt again.
	Vocabulary []string
}

// Adversary is a threat given a body, after validation.
type Adversary struct {
	// Persona is what the thing is, in the campaign's language: the text that lands in
	// characters.persona and reaches every prompt that mentions it thereafter.
	Persona string `json:"persona"`
	// Traits are what it IS, mixed in sign on purpose. Because a target's tags invert, every
	// positive one here makes the thing HARDER to affect and every negative one makes it
	// easier — so this single list is both "what makes it formidable" and "how it can be
	// beaten", and no second mechanism was needed to express either.
	Traits []ProposedTrait `json:"traits"`
	// Weakness is the slug of the trait that is the way in, and it is always one of Traits.
	Weakness string `json:"weakness"`
	// How is the line saying what exploiting it looks like at the table. Prose for a person to
	// read: nothing keys on it, and the mechanical half is the negative trait itself.
	How string `json:"how"`

	// Raw is the model's unmodified reply and Rejected records what was thrown away, for
	// Reading's and Chronicle's reason: a pass that produced nothing is the one worth
	// diagnosing.
	Raw      string   `json:"-"`
	Rejected []string `json:"-"`
}

// rawAdversary is the wire shape, and it is two arrays where Adversary holds one.
//
// The split exists only in the grammar, to make an unbeatable thing unemittable; by the time
// anything downstream sees a body it is one list carrying both signs, because that is what the
// sheet stores and what the referee reads. Nothing outside this file knows there were two.
type rawAdversary struct {
	Persona  string     `json:"persona"`
	Hard     []rawTrait `json:"hard"`
	WaysIn   []rawTrait `json:"ways_in"`
	Weakness string     `json:"weakness"`
	How      string     `json:"how"`
}

// rawTrait carries no polarity: which array it arrived in says the sign, and the catalog
// overrules that in turn.
type rawTrait struct {
	Slug string `json:"slug"`
	Why  string `json:"why"`
}

// Adversarist gives a threat a body: a description, what makes it hard, and the way in.
//
// A dedicated agent rather than the composer followed by the reader, and the reason is the
// budget. That pairing is two generations (~17s and ~8s measured) producing eight card fields
// aimed at a person with fears and relationships — half of them wrong for a flood or a plague —
// and this runs inside a scene close already measured at ~18s. One generation, four keys, and
// the two things the feature is actually about.
type Adversarist struct {
	client *kobold.Client
}

// NewAdversarist builds the agent.
func NewAdversarist(client *kobold.Client) *Adversarist { return &Adversarist{client: client} }

const adversarySystem = `You are giving a body to something that has been coming for the player character in a tabletop roleplaying game. It has a name and a line about it, and nothing else. Decide what it actually is.

Answer five things.

1. "persona": what this thing is, in two or three sentences. What it looks like, how it moves, what it wants. Concrete enough that someone could describe it walking into a room. This is a real being or force in the world, not a plot device - write it as something that exists whether or not anyone is watching.

2. "hard": three or four lasting qualities that make it FORMIDABLE - the reasons it is dangerous and difficult to stop. Each needs a "why" saying what about this thing makes it true.

3. "ways_in": one or two lasting qualities that LIMIT it - the things it cannot do, where it is soft, what it will not leave behind. Each needs a "why" as well. These are not injuries and not bad luck: they are true of it on an ordinary day, and they are what gives anyone a chance against it. ONE that is really true of this thing beats two that are nearly true. If only one fits, write one.

4. "weakness": the slug of the ONE entry in "ways_in" that is the best way to bring this thing down. It must be one of the slugs you just wrote there.

5. "how": one or two sentences on what taking advantage of that weakness actually looks like - what someone would have to do, and what it would cost them. Concrete: a thing to try, not a category.

Rules:
- "slug" is lowercase English, hyphenated, never translated: thick-hided, cold-blooded.
- Prefer a slug from the known list over inventing one. Invent only when the list has nothing close.
- Do NOT give it a passing state - wounded, afraid, hidden, cornered. Those come from play. Only what is true of it on an ordinary day.
- Do not decide what the player character does about it, and do not narrate it arriving. Somebody else writes that scene.

Reply with JSON only.`

// Embody turns a threat into a character the dice can reach.
//
// One retry, showing the model its own bad output, then the call fails visibly — the reader's
// shape and the skill check's. The retry is worth more here than in either of those, because
// the commonest bad answer is not malformed JSON but a monster with nothing but strengths, and
// that is exactly what parseAdversary refuses.
func (a *Adversarist) Embody(ctx context.Context, in AdversaryInput) (Adversary, error) {
	msgs := []kobold.Message{
		{Role: kobold.RoleSystem, Content: a.systemPrompt(in)},
		{Role: kobold.RoleUser, Content: in.userMessage()},
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		out, err := a.client.Chat(ctx, kobold.ChatRequest{
			Messages:  msgs,
			MaxTokens: adversaryMaxTokens,
			// Warmer than the reader's 0.2, which is classification, and cooler than narration.
			// This is invention with a shape: two runs over the same threat SHOULD differ, but
			// a monster whose traits do not follow from its own description is not usable.
			Temperature: 0.6,
			Grammar:     AdversaryGrammar,
		})
		if err != nil {
			return Adversary{}, err
		}
		adversary, err := parseAdversary(out, in.NarrativeLang)
		if err == nil {
			return adversary, nil
		}
		lastErr = err

		msgs = append(msgs,
			kobold.Message{Role: kobold.RoleAssistant, Content: out},
			kobold.Message{Role: kobold.RoleUser, Content: "That was not usable: " + err.Error() +
				". Reply with JSON only, in the required shape."},
		)
	}
	return Adversary{}, apperr.New(apperr.CodeKoboldBadResponse,
		"adversary unusable after a retry: %v", lastErr)
}

func (a *Adversarist) systemPrompt(in AdversaryInput) string {
	return join(
		adversarySystem,
		section("The world", in.Canon),
		section("Known trait slugs", strings.Join(in.Vocabulary, ", ")),
		section("It is coming for", in.PlayerName),
		// The split the reader documents, and it is the same split: slugs are the mechanics key
		// and must stay English, while everything a person reads must not.
		"Write \"persona\", every \"why\" and \"how\" in "+LanguageName(in.NarrativeLang)+
			". Keep every \"slug\" and \"weakness\" in lowercase English.",
	)
}

func (in AdversaryInput) userMessage() string {
	detail := strings.TrimSpace(in.Detail)
	if detail == "" {
		detail = "(nothing more was written about it)"
	}
	return join(section("Name", in.Name), section("What happens when it arrives", detail))
}

// parseAdversary decodes and validates.
//
// Treated as untrusted text every time: a grammar KoboldCpp cannot parse is discarded and
// generation proceeds completely unconstrained, with no error at all.
//
// It refuses two things and repairs a third; the comment at each site says which and why.
func parseAdversary(out, lang string) (Adversary, error) {
	var raw rawAdversary
	if err := json.Unmarshal([]byte(closeJSON(extractJSON(out))), &raw); err != nil {
		return Adversary{}, fmt.Errorf("decoding: %w", err)
	}

	adversary := Adversary{
		Raw:     out,
		Persona: strings.TrimSpace(raw.Persona),
		How:     strings.TrimSpace(raw.How),
	}
	if adversary.Persona == "" {
		return Adversary{}, fmt.Errorf("no persona: the thing still has no description")
	}

	// The sign comes from the array the entry arrived in, and then the CATALOG overrules it - so
	// a known slug filed under the wrong heading is re-sorted rather than believed. That
	// inversion is why the "at least one way in" check below reads the RESULT rather than the
	// input array: a model that put `strong` under ways_in has given nobody a chance at anything.
	seen := map[string]bool{}
	take := func(in []rawTrait, polarity, max int) {
		kept := 0
		for _, p := range in {
			if kept >= max {
				return
			}
			slug := rules.NormalizeSlug(p.Slug)
			switch {
			case slug == "" || seen[slug]:
				continue
			case isPlaceholderSlug(slug):
				// Measured on the skill check: asked what happens when nothing happens, a model
				// answers "none". Asked what limits a thing, it does the same.
				adversary.Rejected = append(adversary.Rejected, "placeholder slug "+slug)
				continue
			}
			seen[slug] = true

			tag, ok := rules.NormalizeTrait(rules.Tag{Slug: slug, Polarity: polarity}, lang)
			if !ok {
				// Almost always a condition: asked what makes a monster dangerous, a model
				// reaches for "armoured", which is a state something can be put into and out of.
				adversary.Rejected = append(adversary.Rejected, "not a trait: "+slug)
				continue
			}
			_, known := rules.CanonicalTrait(slug)
			adversary.Traits = append(adversary.Traits, ProposedTrait{
				Slug:     tag.Slug,
				Polarity: tag.Polarity,
				Label:    tag.Label,
				Known:    known,
				Why:      strings.TrimSpace(p.Why),
			})
			kept++
		}
	}
	take(raw.Hard, 1, MaxAdversaryStrengths)
	take(raw.WaysIn, -1, MaxAdversaryWaysIn)

	// The backstop, not the defence. The GRAMMAR is what makes an unbeatable thing unemittable -
	// `softs` requires an entry - and this catches the residue that survives it: every way in
	// being a condition, a placeholder, a duplicate of a strength, or a catalog slug whose real
	// polarity turns out to be positive. Refused rather than repaired, because there is nothing
	// to fall back to: Go cannot invent a weakness without inventing a trait, and the catalog's
	// polarity is the one thing a model is never allowed to decide.
	if firstNegative(adversary.Traits) == "" {
		return Adversary{}, fmt.Errorf(
			"no trait with polarity -1: a thing with no way to beat it is not an opponent")
	}

	adversary.Weakness = rules.NormalizeSlug(raw.Weakness)
	if !isWeakness(adversary.Traits, adversary.Weakness) {
		// REPAIRED where the two checks above refuse, and the asymmetry is deliberate: naming
		// the wrong way in costs a line of prose, while a retry costs a whole generation on a
		// scene close.
		adversary.Rejected = append(adversary.Rejected,
			"weakness names no way in: "+raw.Weakness)
		adversary.Weakness = firstNegative(adversary.Traits)
	}
	return adversary, nil
}

// isWeakness reports whether a slug names a negative trait on the list.
func isWeakness(traits []ProposedTrait, slug string) bool {
	if slug == "" {
		return false
	}
	for _, t := range traits {
		if t.Slug == slug && t.Polarity < 0 {
			return true
		}
	}
	return false
}

// firstNegative is the fallback weakness. Never called with no negative present: parseAdversary
// has already refused that case.
func firstNegative(traits []ProposedTrait) string {
	for _, t := range traits {
		if t.Polarity < 0 {
			return t.Slug
		}
	}
	return ""
}

// Strengths returns the traits that make it hard, which is what an opening beat may show.
//
// Split from Weaknesses because the two go to different places, and that asymmetry is the point.
// A scene opening is handed the strengths to describe; the weakness reaches the player through
// the DICE — it inverts, so every roll against the thing is quietly easier for it — and through
// the sheet. Handing the opening a list of ways to kill the thing it is introducing is the same
// mistake as a GM narrating the answer.
func (a Adversary) Strengths() []rules.Tag {
	out := make([]rules.Tag, 0, len(a.Traits))
	for _, t := range a.Traits {
		if t.Polarity > 0 {
			out = append(out, rules.Tag{Slug: t.Slug, Polarity: t.Polarity, Label: t.Label})
		}
	}
	return out
}

// Weaknesses returns the traits that are ways in, the weakness first.
func (a Adversary) Weaknesses() []rules.Tag {
	out := make([]rules.Tag, 0, len(a.Traits))
	for _, t := range a.Traits {
		if t.Polarity < 0 && t.Slug == a.Weakness {
			out = append(out, rules.Tag{Slug: t.Slug, Polarity: t.Polarity, Label: t.Label})
		}
	}
	for _, t := range a.Traits {
		if t.Polarity < 0 && t.Slug != a.Weakness {
			out = append(out, rules.Tag{Slug: t.Slug, Polarity: t.Polarity, Label: t.Label})
		}
	}
	return out
}
