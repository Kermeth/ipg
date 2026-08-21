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

// ReaderGrammar constrains a reading of a character's description.
//
// Compact, like every grammar here except the plot checker's. That exception exists because a
// compact grammar made the checker report zero problems on a blatant contradiction three runs
// out of three — straight after `[` the cheapest continuation is `]`, which biases a list
// toward being empty. A proposer has the same shape, so this grammar was written spaced and
// then measured against a compact one over the same card, three runs each:
//
//	spaced    7 traits over 3 runs, 0 empty, ~11.5s a reading
//	compact   9 traits over 3 runs, 0 empty,  ~8.0s a reading
//
// The bias did not reproduce, and compact was better on every axis: faster, since whitespace
// is generated tokens on a sequential server, and more complete — spaced found only Torvin's
// long-term goal where compact found both. The plot checker's exception is a measurement, not
// a principle, and this is what measuring it again said.
//
// `goal` can be the empty string, and that matters. A description that states no ambition must
// have a way to say so; with only `prose` available the model has no choice but to invent one,
// and an invented goal is worse than none because it reads as authored.
//
// No label and no scope, as everywhere else: the trait catalog supplies both, in the campaign's
// language, so the model never picks display text and never decides how long something lasts.
const ReaderGrammar = `root  ::= "{\"traits\":" items ",\"long_term_goal\":" goal ",\"short_term_goal\":" goal "}"
items ::= "[" (item ("," item)*)? "]"
item  ::= "{\"slug\":" slug ",\"polarity\":" pol ",\"why\":" prose "}"
slug  ::= "\"" [a-z0-9-]+ "\""
pol   ::= "-1" | "1"
goal  ::= "\"\"" | prose
prose ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""`

// MaxProposals caps a reading.
//
// A rich card yields twenty plausible traits, and a review panel of twenty checkboxes is one
// nobody reads — which defeats the point of proposing rather than applying. Eight is more
// than a character needs and few enough to look at.
const MaxProposals = 8

// ReaderInput is one character's description, ready to be read.
type ReaderInput struct {
	NarrativeLang string
	// Name is who this is, so the reasons can refer to them rather than to "the character".
	Name string
	// Card is the rendered description, already budgeted by internal/memory — the same
	// arrangement as NPCInput.Digest, and for the same reason: the agent assembles prompts,
	// not token budgets.
	Card string
	// Existing traits, shown so the reading adds to a character rather than restating them.
	Existing []rules.Tag
	// Vocabulary is rules.TraitSlugs — the trait catalog, never the condition catalog. Offering
	// the referee's vocabulary here would invite a permanent "wounded".
	Vocabulary []string
	// WantShortTerm is false for the player character, who has a long-term drive and nothing
	// else: a short-term objective is the current scene's business, and the player's is theirs.
	WantShortTerm bool
}

// ProposedTrait is one trait the reading suggests, with its reason.
type ProposedTrait struct {
	Slug     string `json:"slug"`
	Polarity int    `json:"polarity"`
	// Why is the line in the description that produced it, in the campaign's language. It is
	// what makes review possible: a proposal nobody can check is a proposal nobody should
	// accept.
	Why string `json:"why"`
	// Label and Known are derived from the catalog after parsing, never read from the model.
	Label string `json:"-"`
	Known bool   `json:"-"`
}

// Reading is what the agent made of a description, after validation.
type Reading struct {
	Traits        []ProposedTrait `json:"traits"`
	LongTermGoal  string          `json:"long_term_goal"`
	ShortTermGoal string          `json:"short_term_goal"`
	// Raw is the model's unmodified reply, and Rejected records what was thrown away. Both
	// exist for the same reason they do on Chronicle: a pass that produced nothing is the one
	// worth diagnosing.
	Raw      string   `json:"-"`
	Rejected []string `json:"-"`
}

// Reader turns a written description into traits and goals to propose.
//
// It only ever proposes. Nothing it returns reaches a character sheet without someone ticking
// a box, which is the same discipline the plot checker follows and for the same reason: a
// model reading prose about a person will sometimes be confidently wrong, and a wrong trait
// is not a visible error — it is a silent ±1 on every future roll.
type Reader struct {
	client *kobold.Client
}

// NewReader builds the agent.
func NewReader(client *kobold.Client) *Reader { return &Reader{client: client} }

const readerSystem = `You are reading a character's written description for a tabletop roleplaying game.

Decide two things.

1. "traits": what this character IS, as lasting qualities that would help or hinder them when
   they try something. Training, temperament, a lasting injury, a reputation. Propose only what
   the description actually supports, and give the reason in "why" — the part of the description
   that made you say it.

2. "long_term_goal" and "short_term_goal": what they are ultimately after, and what they are
   working on now. Use "" for either if the description does not say. Do not invent an ambition
   for a character who has none written.

Trait rules:
- "slug" is lowercase English, hyphenated, never translated: sword-trained, hot-tempered.
- Prefer a slug from the known list over inventing one.
- "polarity" is 1 for something that would help them, -1 for something that would hinder.
- Do NOT propose a passing state — wounded, tired, afraid, hidden. Those come from play. Only
  what is true of them on an ordinary day.
- Do not restate a trait they already have.
- Four or five good traits beat a dozen thin ones. An empty list is a fine answer for a
  description that says nothing mechanical.

Reply with JSON only.`

// Read proposes traits and goals from a description.
//
// One retry, showing the model its own bad output, then the call fails visibly — the same
// shape as the skill check. Beyond that the author is better served by an error than by a
// third guess.
func (r *Reader) Read(ctx context.Context, in ReaderInput) (Reading, error) {
	msgs := []kobold.Message{
		{Role: kobold.RoleSystem, Content: r.systemPrompt(in)},
		{Role: kobold.RoleUser, Content: in.userMessage()},
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		out, err := r.client.Chat(ctx, kobold.ChatRequest{
			Messages:  msgs,
			MaxTokens: 450,
			// Low: reading a description is classification, not storytelling. Two runs over
			// the same card should not disagree about what it says.
			Temperature: 0.2,
			Grammar:     ReaderGrammar,
		})
		if err != nil {
			return Reading{}, err
		}
		reading, err := parseReading(out, in.NarrativeLang)
		if err == nil {
			if !in.WantShortTerm {
				reading.ShortTermGoal = ""
			}
			return reading, nil
		}
		lastErr = err

		// Show the model its own bad output; a bare "try again" tends to reproduce it.
		msgs = append(msgs,
			kobold.Message{Role: kobold.RoleAssistant, Content: out},
			kobold.Message{Role: kobold.RoleUser, Content: "That was not valid. Reply with JSON only, in the required shape."},
		)
	}
	return Reading{}, apperr.New(apperr.CodeKoboldBadResponse,
		"character reading unusable after a retry: %v", lastErr)
}

func (r *Reader) systemPrompt(in ReaderInput) string {
	// Phrased around the JSON keys, and never as a bare sentence. Measured: with the terser
	// wording "Both goals are wanted." the model returned exactly that string AS the goal,
	// three runs out of three — a line of instruction floating in a prompt reads as content.
	goals := `Fill in "long_term_goal" and "short_term_goal" from the description.`
	if !in.WantShortTerm {
		goals = `Fill in "long_term_goal" from the description. Leave "short_term_goal" as "".`
	}
	return join(
		readerSystem,
		section("Character", in.Name),
		section("Traits they already have", renderTags(in.Existing)),
		section("Known trait slugs", strings.Join(in.Vocabulary, ", ")),
		goals,
		// The split matters and is easy to get wrong: slugs are the mechanics key and must
		// stay English, while "why" is read by a person and must not.
		"Write every \"why\" and both goals in "+LanguageName(in.NarrativeLang)+
			". Keep every \"slug\" in lowercase English.",
	)
}

func (in ReaderInput) userMessage() string {
	card := strings.TrimSpace(in.Card)
	if card == "" {
		return "(nothing has been written about them)"
	}
	return card
}

// parseReading decodes and validates.
//
// Treated as untrusted text every time: a grammar KoboldCpp cannot parse is discarded and
// generation proceeds completely unconstrained, with no error at all.
func parseReading(out, lang string) (Reading, error) {
	var raw Reading
	if err := json.Unmarshal([]byte(extractJSON(out)), &raw); err != nil {
		return Reading{}, fmt.Errorf("decoding: %w", err)
	}

	reading := Reading{
		Raw:           out,
		LongTermGoal:  cleanGoal(raw.LongTermGoal),
		ShortTermGoal: cleanGoal(raw.ShortTermGoal),
	}

	seen := map[string]bool{}
	for _, p := range raw.Traits {
		slug := rules.NormalizeSlug(p.Slug)
		switch {
		case slug == "" || seen[slug]:
			continue
		case isPlaceholderSlug(slug):
			// Measured on the skill check: asked what happens when nothing happens, a model
			// answers "none". Asked what a plain description implies, it does the same.
			reading.Rejected = append(reading.Rejected, "placeholder slug "+slug)
			continue
		}
		seen[slug] = true

		tag, ok := rules.NormalizeTrait(rules.Tag{Slug: slug, Polarity: p.Polarity}, lang)
		if !ok {
			// Almost always a condition: a description mentioning an old wound invites
			// "wounded", which as a permanent tag could never be healed.
			reading.Rejected = append(reading.Rejected, "not a trait: "+slug)
			continue
		}
		_, known := rules.CanonicalTrait(slug)
		reading.Traits = append(reading.Traits, ProposedTrait{
			Slug:     tag.Slug,
			Polarity: tag.Polarity,
			Label:    tag.Label,
			Known:    known,
			Why:      strings.TrimSpace(p.Why),
		})
		if len(reading.Traits) == MaxProposals {
			break
		}
	}
	return reading, nil
}

// cleanGoal drops a goal that is really the model saying there isn't one.
func cleanGoal(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || isPlaceholderSlug(rules.NormalizeSlug(s)) {
		return ""
	}
	return s
}
