package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/kobold"
)

// ChroniclerGrammar constrains the scene-end extraction.
//
// Positive classes and no whitespace rule, for the reasons set out in grammar.go. This is the
// longest generation in the app, so compactness matters most here. Prose allows ordinary
// punctuation and accented letters so a Spanish campaign can be summarised properly.
const ChroniclerGrammar = `root ::= "{\"title\":" prose ",\"summary\":" prose ",\"facts\":" facts ",\"episodes\":" episodes ",\"updates\":" updates "}"
facts    ::= "[" (fact ("," fact)*)? "]"
fact     ::= "{\"text\":" prose ",\"witnesses\":" names ",\"salience\":" sal "}"
episodes ::= "[" (episode ("," episode)*)? "]"
episode  ::= "{\"entity\":" name ",\"text\":" prose ",\"salience\":" sal "}"
updates  ::= "[" (update ("," update)*)? "]"
update   ::= "{\"entity\":" name ",\"disposition_delta\":" delta ",\"reason\":" prose ",\"short_term_goal\":" prose ",\"goal_status\":" status "}"
names    ::= "[" (name ("," name)*)? "]"
status   ::= "\"active\"" | "\"blocked\"" | "\"achieved\"" | "\"abandoned\""
delta    ::= "-2" | "-1" | "0" | "1" | "2"
sal      ::= "1" | "2" | "3" | "4" | "5"
name     ::= "\"" [a-zA-Z0-9 '-]* "\""
prose    ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""`

// ChronicleInput is one scene handed to the chronicler.
type ChronicleInput struct {
	NarrativeLang string
	Canon         string
	// PlayerName and Present are the entity names the extraction may refer to. Anything
	// outside this list is rejected on the way in, so the chronicler cannot invent people.
	PlayerName string
	Present    []string
	// Transcript is the scene, oldest first.
	Transcript []Exchange
}

// ChronicleFact is something that happened and who saw it.
type ChronicleFact struct {
	Text      string   `json:"text"`
	Witnesses []string `json:"witnesses"`
	Salience  int      `json:"salience"`
}

// ChronicleEpisode is an event as one entity remembers it.
type ChronicleEpisode struct {
	Entity   string `json:"entity"`
	Text     string `json:"text"`
	Salience int    `json:"salience"`
}

// ChronicleUpdate moves an NPC's feelings and goals.
type ChronicleUpdate struct {
	Entity           string `json:"entity"`
	DispositionDelta int    `json:"disposition_delta"`
	Reason           string `json:"reason"`
	ShortTermGoal    string `json:"short_term_goal"`
	GoalStatus       string `json:"goal_status"`
}

// Chronicle is the extraction, after validation.
type Chronicle struct {
	// Title names the scene in the journal. Short by instruction and by force: a model asked
	// for six words will sometimes write a sentence, and a log of sentences is unreadable.
	Title    string             `json:"title"`
	Summary  string             `json:"summary"`
	Facts    []ChronicleFact    `json:"facts"`
	Episodes []ChronicleEpisode `json:"episodes"`
	Updates  []ChronicleUpdate  `json:"updates"`
	// Raw is the model's unmodified reply, stored in the audit trail so a bad pass can be
	// diagnosed against what was actually applied.
	Raw string `json:"-"`
	// Rejected records what was thrown away and why, for the same reason.
	Rejected []string `json:"rejected,omitempty"`
}

// Chronicler extracts durable memory from a finished scene.
//
// It runs off the player's turn, on the same serialized queue, because KoboldCpp can only do
// one thing at a time and a player waiting on bookkeeping is a player watching a spinner.
type Chronicler struct {
	client *kobold.Client
}

// NewChronicler builds the agent.
func NewChronicler(client *kobold.Client) *Chronicler { return &Chronicler{client: client} }

const chroniclerSystem = `You are the record-keeper of a tabletop roleplaying game. A scene has ended.

Extract what should be remembered. Be sparing: record what will still matter in ten sessions,
not everything that happened.

- "title": what to call this scene, at most six words. No punctuation at the end.
- "summary": two or three sentences covering the scene.
- "facts": things that are now true of the world. For each, list ONLY the characters who were
  present and actually saw or heard it. A character who was not there must not be listed.
- "episodes": what a specific character will personally remember, in their own terms.
- "updates": how a character's feelings or goals changed, if they did.

Salience is 1 for a detail and 5 for something that changes everything.
Only ever refer to characters by their exact name from the list given.

Reply with JSON only.`

// Extract runs the chronicler over a scene.
//
// Validation is strict and rejections are recorded rather than silently dropped: this pass
// rewrites world state with nobody watching, so a wrong entity name or an out-of-range delta
// must be impossible to apply, and diagnosable afterwards.
func (c *Chronicler) Extract(ctx context.Context, in ChronicleInput) (Chronicle, error) {
	out, err := c.client.Chat(ctx, kobold.ChatRequest{
		Messages: []kobold.Message{
			{Role: kobold.RoleSystem, Content: c.systemPrompt(in)},
			{Role: kobold.RoleUser, Content: renderTranscript(in.Transcript)},
		},
		MaxTokens: 700,
		// Low: this is bookkeeping, not storytelling.
		Temperature: 0.2,
		Grammar:     ChroniclerGrammar,
	})
	if err != nil {
		return Chronicle{}, err
	}

	ch, err := parseChronicle(out, in.knownNames())
	if err != nil {
		return Chronicle{}, apperr.New(apperr.CodeKoboldBadResponse, "chronicle unusable: %v", err)
	}
	return ch, nil
}

func (in ChronicleInput) knownNames() map[string]string {
	known := map[string]string{}
	if in.PlayerName != "" {
		known[strings.ToLower(in.PlayerName)] = in.PlayerName
	}
	for _, n := range in.Present {
		known[strings.ToLower(strings.TrimSpace(n))] = n
	}
	return known
}

// parseChronicle decodes and validates, dropping anything that names an unknown entity.
func parseChronicle(out string, known map[string]string) (Chronicle, error) {
	text := extractJSON(out)

	var raw Chronicle
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return Chronicle{}, fmt.Errorf("decoding: %w", err)
	}
	raw.Raw = out

	resolve := func(name string) (string, bool) {
		canonical, ok := known[strings.ToLower(strings.TrimSpace(name))]
		return canonical, ok
	}

	ch := Chronicle{
		Title:   trimTitle(raw.Title),
		Summary: strings.TrimSpace(raw.Summary),
		Raw:     out,
	}

	for _, f := range raw.Facts {
		f.Text = strings.TrimSpace(f.Text)
		if f.Text == "" {
			continue
		}
		var witnesses []string
		for _, w := range f.Witnesses {
			if canonical, ok := resolve(w); ok {
				witnesses = append(witnesses, canonical)
			} else {
				ch.Rejected = append(ch.Rejected,
					fmt.Sprintf("unknown witness %q on fact %q", w, truncate(f.Text)))
			}
		}
		// A fact nobody witnessed can never be retrieved, so it is not worth storing.
		if len(witnesses) == 0 {
			ch.Rejected = append(ch.Rejected, fmt.Sprintf("no known witness for fact %q", truncate(f.Text)))
			continue
		}
		f.Witnesses = witnesses
		f.Salience = clamp(f.Salience, 1, 5)
		ch.Facts = append(ch.Facts, f)
	}

	for _, e := range raw.Episodes {
		e.Text = strings.TrimSpace(e.Text)
		canonical, ok := resolve(e.Entity)
		if !ok || e.Text == "" {
			ch.Rejected = append(ch.Rejected,
				fmt.Sprintf("episode for unknown entity %q", e.Entity))
			continue
		}
		e.Entity = canonical
		e.Salience = clamp(e.Salience, 1, 5)
		ch.Episodes = append(ch.Episodes, e)
	}

	for _, u := range raw.Updates {
		canonical, ok := resolve(u.Entity)
		if !ok {
			ch.Rejected = append(ch.Rejected, fmt.Sprintf("update for unknown entity %q", u.Entity))
			continue
		}
		u.Entity = canonical
		// A single scene can nudge a relationship, never transform it. Without this cap a
		// runaway pass could swing an NPC from devoted to hostile in one exchange.
		u.DispositionDelta = clamp(u.DispositionDelta, -2, 2)
		u.Reason = strings.TrimSpace(u.Reason)
		u.ShortTermGoal = strings.TrimSpace(u.ShortTermGoal)
		switch u.GoalStatus {
		case "active", "blocked", "achieved", "abandoned":
		default:
			u.GoalStatus = ""
		}
		ch.Updates = append(ch.Updates, u)
	}

	return ch, nil
}

func (c *Chronicler) systemPrompt(in ChronicleInput) string {
	names := make([]string, 0, len(in.Present)+1)
	if in.PlayerName != "" {
		names = append(names, in.PlayerName+" (the player)")
	}
	names = append(names, in.Present...)

	return join(
		chroniclerSystem,
		section("World", in.Canon),
		section("Characters", strings.Join(names, ", ")),
		// The record is written in the campaign's language because everything downstream —
		// digests, retrieval, summaries — reads it back in that language.
		languageDirective(in.NarrativeLang),
	)
}

func renderTranscript(turns []Exchange) string {
	var b strings.Builder
	for _, t := range turns {
		who := "Narrator"
		switch t.Role {
		case "player":
			who = "Player"
		case "npc":
			who = "NPC"
		}
		fmt.Fprintf(&b, "%s: %s\n", who, t.Content)
	}
	if b.Len() == 0 {
		return "(nothing happened)"
	}
	return b.String()
}

// extractJSON pulls the object out of a reply, tolerating markdown fences and stray prose —
// which is what an unconstrained model produces when a grammar silently fails.
func extractJSON(out string) string {
	text := strings.TrimSpace(out)
	if strings.HasPrefix(text, "```") {
		if i := strings.Index(text, "\n"); i >= 0 {
			text = text[i+1:]
		}
		text = strings.TrimSuffix(strings.TrimSpace(text), "```")
	}
	if i, j := strings.Index(text, "{"), strings.LastIndex(text, "}"); i >= 0 && j > i {
		text = text[i : j+1]
	}
	return text
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// trimTitle keeps a scene name to a headline. The grammar cannot count words, so this does.
func trimTitle(s string) string {
	s = strings.Trim(strings.TrimSpace(s), " .,;:!?-")
	if words := strings.Fields(s); len(words) > 8 {
		s = strings.Join(words[:8], " ")
	}
	return s
}

func truncate(s string) string {
	if len([]rune(s)) <= 40 {
		return s
	}
	return string([]rune(s)[:40]) + "…"
}
