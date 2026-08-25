package memory

import (
	"fmt"
	"strings"
)

// Card is the authored description of a character, in the same fixed shape the store holds.
//
// Declared here rather than imported so this package stays pure — it knows nothing about
// SQLite, and the service maps one to the other.
type Card struct {
	Appearance    string
	Manner        string
	Background    string
	Beliefs       string
	Fears         string
	Relationships string
	Secrets       string
	Speech        string
}

// CardBudget is the token ceiling for the card alone, inside whatever budget contains it.
//
// A sub-budget rather than a share of the whole, so the two cannot starve each other: without
// it a richly written card would push out every remembered episode, and a talkative campaign
// would push out the description of who the character is. Roughly 770 characters at the
// estimator's 3.5 per token — two to four filled fields at the length people actually write.
const CardBudget = 220

// ReaderBudget is what the reader agent is shown of a card.
//
// Larger than CardBudget because it is a one-off authoring call rather than a per-turn cost,
// and the reader genuinely wants the whole card: traits emerge from combinations of fields.
const ReaderBudget = 600

// cardField identifies one field so the order can differ by audience.
type cardField int

const (
	fieldAppearance cardField = iota
	fieldManner
	fieldBackground
	fieldBeliefs
	fieldFears
	fieldRelationships
	fieldSecrets
	fieldSpeech
)

// npcCardOrder is the priority for a character speaking as themselves.
//
// Manner first because it changes generated behaviour directly; beliefs and fears next because
// they are why an NPC refuses, insists, or can be levered.
//
// Appearance was LAST here for twelve milestones, on the reasoning that an NPC has no use for a
// description of their own face. That reasoning was sound while the unspoken half of an NPC's
// line was written in the first person: somebody saying "I set the hammer down" is not looking
// at themselves. It stopped being sound when ProseFormatNPC moved that half into the third
// person and named the character in it, because the sentence is now written from outside and
// has to describe somebody. Left at the bottom of a 220-token sub-budget, appearance is the
// field most likely to be the one that does not fit, which would leave the description to be
// invented fresh every turn — a character whose scar moves.
var npcCardOrder = []cardField{
	fieldManner, fieldAppearance, fieldBeliefs, fieldFears, fieldSecrets,
	fieldRelationships, fieldSpeech, fieldBackground,
}

// narratorCardOrder is the priority for an agent describing a character from outside.
//
// The inversion is the point: describing people is the Narrator's job, so appearance leads.
//
// Three fields are absent, and their absence is load-bearing:
//
//   - Secrets. A secret belongs to whoever is keeping it. The Narrator narrates the world, and
//     a secret in its context window is in its prose within a few turns.
//   - Voice and Speech. "Never speak for the player" is the most repeated instruction in the
//     Narrator's prompt; handing it the player's speech samples is handing it the tool to
//     break that rule. Nothing voices the player character, so nothing needs them.
var narratorCardOrder = []cardField{
	fieldAppearance, fieldManner, fieldBackground,
	fieldRelationships, fieldBeliefs, fieldFears,
}

// value reads one field.
func (c Card) value(f cardField) string {
	switch f {
	case fieldAppearance:
		return c.Appearance
	case fieldManner:
		return c.Manner
	case fieldBackground:
		return c.Background
	case fieldBeliefs:
		return c.Beliefs
	case fieldFears:
		return c.Fears
	case fieldRelationships:
		return c.Relationships
	case fieldSecrets:
		return c.Secrets
	case fieldSpeech:
		return c.Speech
	}
	return ""
}

// Empty reports whether any field has been written.
func (c Card) Empty() bool {
	for f := fieldAppearance; f <= fieldSpeech; f++ {
		if strings.TrimSpace(c.value(f)) != "" {
			return false
		}
	}
	return true
}

// secondPersonLead is how each field is introduced to a character being themselves.
var secondPersonLead = map[cardField]string{
	fieldAppearance:    "What people see when they look at you",
	fieldManner:        "How you carry yourself",
	fieldBackground:    "Where you came from",
	fieldBeliefs:       "What you hold to",
	fieldFears:         "What you fear",
	fieldRelationships: "Who matters to you",
	fieldSecrets:       "What you keep to yourself",
	fieldSpeech:        "You have said things like",
}

// thirdPersonLead is how each field is introduced to an agent describing someone.
var thirdPersonLead = map[cardField]string{
	fieldAppearance:    "Appearance",
	fieldManner:        "Manner",
	fieldBackground:    "Background",
	fieldBeliefs:       "Beliefs",
	fieldFears:         "Fears",
	fieldRelationships: "Relationships",
	fieldSecrets:       "Secrets",
	fieldSpeech:        "Speech",
}

// cardLines renders each non-empty field as one self-describing line, in the given order.
//
// Self-describing rather than grouped under a heading, for two reasons. Skipping a field that
// does not fit then reads naturally at any budget, where a heading over a gap does not. And an
// empty heading is an invitation for the model to fill it — the same reason agents.section
// omits a section with no body.
func cardLines(c Card, order []cardField, secondPerson bool) []string {
	leads := thirdPersonLead
	if secondPerson {
		leads = secondPersonLead
	}
	out := make([]string, 0, len(order))
	for _, f := range order {
		v := strings.TrimSpace(c.value(f))
		if v == "" {
			continue
		}
		out = append(out, fmt.Sprintf("%s: %s\n", leads[f], v))
	}
	return out
}

// CardBlock renders a card in the third person, for an agent that describes a character
// rather than being one.
//
// A whole field is skipped when it does not fit, never truncated, and the scan continues so a
// shorter field further down is still admitted — canon's rule, and canon's reason: half a
// description of a person is a mis-description of them.
func CardBlock(c Card, budget int, count Counter) (Digest, error) {
	if count == nil {
		count = estimate
	}
	d := Digest{Budget: budget}
	if budget <= 0 {
		return d, nil
	}

	var b strings.Builder
	for _, line := range cardLines(c, narratorCardOrder, false) {
		n, err := count(line)
		if err != nil {
			return Digest{}, fmt.Errorf("counting tokens: %w", err)
		}
		if d.Tokens+n > budget {
			d.Omitted++
			continue
		}
		b.WriteString(line)
		d.Tokens += n
	}
	d.Text = strings.TrimRight(b.String(), "\n")
	return d, nil
}
