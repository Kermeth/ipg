package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/kobold"
)

// The premise grammar, and three measured decisions are baked into its shape.
//
// FIRST: `name` comes LAST. Asked for first — the obvious order, and the order this started in
// — a world-only form returned `"name":""` twelve times out of twelve, across two phrasings,
// two orderings of the prompt and both grammars. A title is a COMPRESSION of the premise, and
// generated before the premise exists it has nothing to compress. Moved after `brief`, the same
// fixture produced "The Drowned City" three times out of three. Key order is not cosmetic in a
// grammar: it is generation order, and it decides what the model has already written when it
// reaches a field.
//
// SECOND: `title` and `brief` cannot be empty; `character_name` and `persona` can. The empty
// alternative is inherited from the composer for its reason — an invented detail reads as
// authored, and the author is one click from accepting it — but it is also the CHEAPEST
// continuation straight after a key, which is the empty-list bias this codebase documents for
// arrays, arriving one level down at a string. In the two-key world-only shape it ate whichever
// field came first, three runs out of three, both times the order was changed. So the two fields
// that always have an answer lose the escape hatch: nobody writes a title in their notes, and a
// campaign with any notes at all has a premise. The two that may genuinely have no answer keep
// it, because a form with no character notes must not acquire a character.
//
// THIRD: every field is LENGTH-BOUNDED, with `{m,n}` repetition. Unbounded, the model ran away:
// asked for a two-field form it wrote the same clause over and over until it hit the token cap,
// producing a 1400-character "title" and a brief containing "- No, that is not right." on
// repeat. The bound makes that structurally impossible rather than unlikely. **This is the only
// grammar in the app using `{m,n}`, so it was probed before being relied on**: a grammar
// KoboldCpp cannot parse is discarded silently and generation then runs completely
// unconstrained, so an unsupported bound would not fail — it would remove every constraint here
// at once. Verified against 1.119 with a rule admitting exactly one string; it was honoured.
const (
	premiseBriefMax   = 255
	premisePersonaMax = 199
	premiseNameMax    = 46
	premiseTitleMax   = 58
)

// PremiseGrammar is the whole form: the world half, the character half, then the title.
var PremiseGrammar = buildPremiseGrammar(true)

// premiseWorldOnlyGrammar drops the two character keys entirely.
//
// A form with no character notes must not acquire a character, and the obvious way to say so —
// `leave "character_name" and "persona" as ""` — does not work. Measured, six runs across two
// phrasings and both orderings: a world-only form came back with all four keys empty every
// single time, having been handed a paragraph about a drowned city. An instruction to blank SOME
// fields generalises to blanking EVERY field, and no rewording survived — including putting the
// positive clause last, where this codebase's own notes say a small model weights hardest.
//
// Removing the keys fixes it, and lets the prompt stop mentioning emptiness at all, which is
// what actually mattered. There is no character-only counterpart: that case wants all four, a
// title and a brief inferred from what the character's notes imply being worth having, and it
// measured fine once nothing was being blanked.
var premiseWorldOnlyGrammar = buildPremiseGrammar(false)

func buildPremiseGrammar(withCharacter bool) string {
	root := `root ::= "{\"brief\":" brief `
	rules := []string{
		// No empty alternative, for the reason `title` has none — and it took a second
		// measurement to see it. Straight after `{"brief":` the cheapest continuation the
		// grammar offers is `""`, which is the empty-list bias this codebase documents for
		// arrays arriving one level down, at a string. In the two-key world-only shape
		// WHICHEVER FIELD CAME FIRST came back empty, three runs out of three, both times the
		// order was changed. A campaign always has a premise: if the author wrote anything at
		// all, there is a sentence to write here, so the escape hatch is removed rather than
		// argued with.
		`brief   ::= "\"" ch rest{0,` + strconv.Itoa(premiseBriefMax) + `}  "\""`,
	}
	if withCharacter {
		root += `",\"character_name\":" who ",\"persona\":" persona `
		rules = append(rules,
			`who     ::= "\"\"" | "\"" ch rest{0,`+strconv.Itoa(premiseNameMax)+`}  "\""`,
			`persona ::= "\"\"" | "\"" ch rest{0,`+strconv.Itoa(premisePersonaMax)+`}  "\""`,
		)
	}
	root += `",\"name\":" title "}"`

	// Only the rules the root actually reaches. An unused rule is harmless to the parser and
	// is still a lie about what this call can produce — and the whole point of the world-only
	// shape is that a character is UNEMITTABLE, which is not something to have to read a root
	// rule carefully to confirm.
	//
	// A leading alphanumeric on every value, which is a project-wide rule with a scar behind
	// it: `"\"" [chars]* "\""` accepts `""` and `","`, and a real tick once returned an event
	// of exactly `,`. The empty string is offered as its own alternative instead, so a field
	// with nothing to say says nothing rather than saying punctuation. `title` has no such
	// alternative: see above.
	rules = append(rules,
		`title   ::= "\"" ch rest{0,`+strconv.Itoa(premiseTitleMax)+`}  "\""`,
		`ch      ::= [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ]`,
		`rest    ::= [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]`,
	)
	return root + "\n" + strings.Join(rules, "\n")
}

// premiseGrammarFor picks the shape this call is allowed to answer in.
func premiseGrammarFor(in PremiseInput) string {
	if strings.TrimSpace(in.CharacterNotes) == "" {
		return premiseWorldOnlyGrammar
	}
	return PremiseGrammar
}

// premiseMaxTokens caps the generation.
//
// Four short fields — a title, a name, a paragraph and a line — against the composer's fifteen,
// so this is a fraction of the app's largest call. The ceiling exists for the same reason the
// composer's does: not as a budget being spent, but so a model that decides to write the first
// chapter in `brief` cannot hold the queue. The prompt is what actually keeps it short.
const premiseMaxTokens = 400

// PremiseInput is what somebody wrote on the new-campaign form.
//
// Two sets of notes rather than one, because they become two different things: the world half
// is saved to `world_notes` where the loremaster and the cartographer read it, and the
// character half to the player character's own `notes` where the composer does. A single box
// would have to be split by a model before either of those buttons could use it.
type PremiseInput struct {
	NarrativeLang string
	// WorldNotes is the setting, already capped by the caller at store.MaxWorldNotes.
	WorldNotes string
	// CharacterNotes is who the player is, capped at store.MaxNotes. Either may be empty —
	// somebody who has only thought about the world should still get a campaign name.
	CharacterNotes string
}

// Premise is the four fields the create form needs, proposed.
//
// Plain strings with no length cap: internal/agents does not import internal/store, so the
// caller trims. The same split Import and Composition already use.
type Premise struct {
	Name          string `json:"name"`
	CharacterName string `json:"character_name"`
	Brief         string `json:"brief"`
	Persona       string `json:"persona"`

	Raw      string `json:"-"`
	Repaired bool   `json:"-"`
}

// Premiser turns the notes on a new-campaign form into the fields beside them.
//
// It only ever proposes, and here the review is the form itself: every value lands in an input
// the author is already looking at and about to edit, which is the same propose-then-accept the
// composer gets from its per-field draft. Nothing is written until Create.
type Premiser struct {
	client *kobold.Client
}

// NewPremiser builds the agent.
func NewPremiser(client *kobold.Client) *Premiser { return &Premiser{client: client} }

const premiseSystem = `You are helping someone start a tabletop roleplaying campaign. They have written rough notes about the world they want to play in, and about the character they want to play. Turn those notes into the four fields the game needs to begin.

Use ONLY what the notes say, or what they plainly imply. If the notes do not support a field,
that field is "". An invented detail is worse than a blank one: the author is about to accept
this, and will read anything you write as something they wrote themselves. "name" is the one
exception, and it is never "".

- "name": what to call the campaign. Nobody writes a title in their notes, so this field is
  WRITTEN rather than found — that is the job, and leaving it empty is not an answer. Build it
  from the nouns and images already in the notes. At most six words, no punctuation at the end,
  no colon and no subtitle.
- "character_name": the player character's name, alone. "" if the notes never name them.
- "brief": one or two sentences of premise, written as something that is TRUE of this world
  right now — the pressure the campaign starts under. This is injected into every prompt for the
  rest of the campaign, so it must be short and it must be about the situation, not about the
  genre. Not a pitch, not a summary of the notes, and never a sentence about the player.
- "persona": one line describing the player character the way a cast list would — who they are
  and what they are doing here.

Reply with JSON only.`

// Draft turns the notes into the fields.
//
// One retry showing the model its own bad output, then a visible failure: the composer's shape
// and the composer's reason. A third guess serves the author worse than an error does, and this
// button is optional — every field it fills can be typed.
func (p *Premiser) Draft(ctx context.Context, in PremiseInput) (Premise, error) {
	if strings.TrimSpace(in.WorldNotes) == "" && strings.TrimSpace(in.CharacterNotes) == "" {
		return Premise{}, apperr.New(apperr.CodeInvalidInput, "no notes to work from")
	}

	msgs := []kobold.Message{
		{Role: kobold.RoleSystem, Content: p.systemPrompt(in)},
		{Role: kobold.RoleUser, Content: in.userMessage()},
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		out, err := p.client.Chat(ctx, kobold.ChatRequest{
			Messages:  msgs,
			MaxTokens: premiseMaxTokens,
			// The composer's 0.3, and for its reason: naming a campaign is composition and
			// needs room to phrase, but not enough room to invent a setting the notes do not
			// describe. The prompt is what holds that line.
			Temperature: 0.3,
			Grammar:     premiseGrammarFor(in),
		})
		if err != nil {
			return Premise{}, err
		}
		drafted, err := ParsePremise(out)
		if err == nil {
			return drafted, nil
		}
		lastErr = err

		// Show the model its own bad output; a bare "try again" tends to reproduce it.
		msgs = append(msgs,
			kobold.Message{Role: kobold.RoleAssistant, Content: out},
			kobold.Message{Role: kobold.RoleUser, Content: "That was not valid. Reply with JSON only, in the required shape."},
		)
	}
	return Premise{}, apperr.New(apperr.CodeKoboldBadResponse,
		"campaign premise unusable after a retry: %v", lastErr)
}

func (p *Premiser) systemPrompt(in PremiseInput) string {
	// Said only when it is true. A blanket "the notes may be missing one half" invites a model
	// to treat both as thin; naming which half is absent is an instruction about this call.
	//
	// Neither branch tells the model to leave anything empty; see premiseWorldOnlyGrammar for
	// what happened when one did. The world-only case is handled by the grammar having no
	// character keys in it at all, so this only has to say what to write.
	var missing string
	switch {
	case strings.TrimSpace(in.CharacterNotes) == "":
		missing = `These notes cover the world only, so you are being asked for two fields rather than four. Write "name" and "brief" from the notes as fully as they allow.`
	case strings.TrimSpace(in.WorldNotes) == "":
		missing = `These notes cover the player character only. Fill in "character_name" and "persona" from them as fully as they allow, and write a short "name" and "brief" from whatever the notes imply about the world this character lives in. No field is "" this time.`
	}

	return join(
		premiseSystem,
		missing,
		// The keys are the parse contract and stay English; every value is read by a person and
		// then by every prose agent for the rest of the campaign, and must not.
		"Write every value in "+LanguageName(in.NarrativeLang)+
			". Keep the JSON keys in English exactly as given.",
	)
}

// userMessage carries the notes themselves, labelled.
//
// Two labelled sections rather than one blob: unlabelled, a paragraph about a rain-soaked city
// and a paragraph about a sellsword read as one description, and the sellsword's home town
// becomes the campaign's premise.
func (in PremiseInput) userMessage() string {
	return join(
		section("Notes about the world", in.WorldNotes),
		section("Notes about the player character", in.CharacterNotes),
	)
}

// ParsePremise reads the model's answer.
//
// Exported and separate from the call for the reason ParseComposition is: the parse is the part
// worth testing without a server, and the repair path is worth being able to point a test at.
func ParsePremise(out string) (Premise, error) {
	text := extractJSON(out)

	var drafted Premise
	if err := json.Unmarshal([]byte(text), &drafted); err != nil {
		// closeJSON returns its input unchanged when there is nothing to close, so genuinely
		// malformed output fails here exactly as it would have. Four short keys make truncation
		// unlikely rather than impossible, and the cost of guarding it is one branch.
		repaired := closeJSON(text)
		if repaired == text {
			return Premise{}, fmt.Errorf("decoding: %w", err)
		}
		if err := json.Unmarshal([]byte(repaired), &drafted); err != nil {
			return Premise{}, fmt.Errorf("decoding: %w", err)
		}
		drafted.Repaired = true
	}
	drafted.Raw = out

	// A campaign's title keeps its article and its own casing — see ProposedCampaignName.
	// ProposedName would strip the "The" and refuse anything reading as a description, which is
	// right for a person and wrong for a title.
	drafted.Name = ProposedCampaignName(collapseLines(drafted.Name))
	// The player IS a person, so the person rule applies: it refuses "a weary sellsword", which
	// is exactly what notes are full of. A refusal drops the name and keeps everything else —
	// the form has a name field the author is already looking at, and losing a good brief over
	// a bad name would be the wrong trade.
	drafted.CharacterName = ProposedName(collapseLines(drafted.CharacterName))
	drafted.Brief = collapseLines(drafted.Brief)
	drafted.Persona = collapseLines(drafted.Persona)
	return drafted, nil
}
