package agents

import (
	"context"
	"encoding/json"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/kobold"
)

// The historian folds a run of summaries into one coarser summary.
//
// A campaign had no memory of its own shape. The Narrator was handed the last six SCENE
// summaries and nothing else, so scene thirty could not know what scene three was about — and
// `LevelSession` and `LevelArc` had been declared in the store, accepted by its validator, and
// never written by anything since M0. The pyramid is what those levels were for.
//
// It is the smallest agent in the app on purpose. One field, no arrays, no entity names to
// validate, and nothing it writes is mechanical: a summary is prose that reaches a prompt, and
// the whole class of danger the chronicler needs guarding against — inventing people, moving
// dispositions, proposing rows — is structurally absent here because there is nowhere for it to
// land. What it can get wrong is being vague, which the prompt spends its words on.
//
// It also costs nothing on most scene ends. The rollup fires once every SessionEvery scenes and
// once every ArcEvery sessions, so the ~18s scene close grows by one generation on one close in
// five rather than on all of them.

// HistorianGrammar constrains the fold to a single prose field.
//
// Compact, and the prose class is the chronicler's verbatim: a Spanish campaign must be able to
// summarise itself in Spanish, and the leading alphanumeric is the guard that stops `""` and
// `","` — a real tick once returned an event of exactly `,`.
const HistorianGrammar = `root  ::= "{\"summary\":" prose "}"
prose ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""`

// HistoryInput is a run of summaries on their way to becoming one.
type HistoryInput struct {
	NarrativeLang string
	// CampaignName and Brief are the only context. Not canon: the historian compresses what
	// happened, and a fold that had the world's rules in front of it would tidy the account
	// towards them — the chronicler's reason, one level up.
	CampaignName string
	Brief        string
	// PlayerName is who the story is about, NAMED, because "them" in a summary of twenty
	// scenes is a pronoun with a dozen candidates.
	PlayerName string
	// Parts are the summaries being folded, oldest first.
	Parts []string
	// Span says what is being folded into what: "scenes" or "sessions". It changes one word in
	// the prompt and is worth the field, because a fold of folds needs to be told that its
	// inputs are already compressed or it writes a summary of the same length back.
	Span string
}

// Span values.
const (
	SpanScenes   = "scenes"
	SpanSessions = "chapters"
)

// Historian writes the coarser summary.
type Historian struct {
	client *kobold.Client
}

// NewHistorian builds the agent.
func NewHistorian(client *kobold.Client) *Historian { return &Historian{client: client} }

const historianSystem = `You are the record-keeper of a long tabletop campaign.

You are given several accounts of what has already happened, in order. Write ONE account of the
whole stretch, as it would be remembered later.

What to keep:
- What changed and cannot be undone: who died, what was learned, what was lost or won, where
  the player went and why.
- Who turned out to matter, by name, and what they wanted.
- Anything still unfinished at the end of the stretch. A thread left hanging is the most useful
  thing in a record, because it is the part the story still has to answer.

What to drop:
- Everything that was settled inside the stretch and left no mark. If it changed nothing, it
  is not part of what happened.
- Blow-by-blow order. This is not a list of the parts you were given; do not write "first...
  then... then". Say what the stretch amounted to.
- Every mechanical term. No dice, no rolls, no conditions, no game words of any kind.

Write it as continuous prose, in the past tense, shorter than what you were given. It has to be
readable on its own by somebody who never saw the parts, so name people and places rather than
referring back to them.

Reply with JSON only.`

// Fold writes one summary of the run.
//
// Best-effort at the call site rather than here: an error is returned plainly, and the caller
// simply leaves the parts unfolded. Nothing is lost by that — unlike a failed chronicle, which
// loses a scene permanently, the summaries this pass would have folded are all still stored and
// still reach the prompt, and the threshold that triggered it is still met at the next scene
// end. A rollup that failed retries itself.
func (h *Historian) Fold(ctx context.Context, in HistoryInput) (string, error) {
	if len(in.Parts) == 0 {
		return "", apperr.New(apperr.CodeInvalidInput, "nothing to fold")
	}

	parts := make([]string, 0, len(in.Parts))
	for _, p := range in.Parts {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, "- "+p)
		}
	}
	if len(parts) == 0 {
		return "", apperr.New(apperr.CodeInvalidInput, "nothing to fold")
	}

	span := in.Span
	if span == "" {
		span = SpanScenes
	}

	out, err := h.client.Chat(ctx, kobold.ChatRequest{
		Messages: []kobold.Message{
			{Role: kobold.RoleSystem, Content: h.systemPrompt(in, span)},
			{Role: kobold.RoleUser, Content: strings.Join(parts, "\n")},
		},
		// Generous next to what it is given, and the cap rather than the floor: the prompt asks
		// for something shorter than the input, and a fold that hits this ceiling has ignored
		// that instruction rather than needed the room.
		MaxTokens: 400,
		// Higher than the chronicler's, lower than the Narrator's. Compression is a judgement
		// about what mattered, and at zero it returns the first part with the others deleted.
		Temperature: 0.4,
		Grammar:     HistorianGrammar,
	})
	if err != nil {
		return "", err
	}

	// Parsed as untrusted text whatever grammar was sent, because a grammar KoboldCpp cannot
	// parse is discarded silently and generation then runs completely unconstrained.
	var parsed struct {
		Summary string `json:"summary"`
	}
	if err := json.Unmarshal([]byte(closeJSON(out)), &parsed); err != nil {
		return "", apperr.Wrap(apperr.CodeKoboldBadResponse, err)
	}
	summary := collapseLines(parsed.Summary)
	if summary == "" {
		return "", apperr.New(apperr.CodeKoboldBadResponse, "the fold came back empty")
	}
	return summary, nil
}

func (h *Historian) systemPrompt(in HistoryInput, span string) string {
	return join(
		historianSystem,
		section("What you are folding", "These are "+span+
			", in order. Your answer replaces all of them."),
		section("The campaign", strings.TrimSpace(in.CampaignName+"\n"+in.Brief)),
		// Named, never "them". Measured elsewhere in this package: an anonymous pronoun in a
		// prompt whose instructions also say "you" collides, and a model resolves it to
		// whichever name the surrounding text mentions.
		section("Who the story is about", in.PlayerName),
		languageDirective(in.NarrativeLang),
	)
}
