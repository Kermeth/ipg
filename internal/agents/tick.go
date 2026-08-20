package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/kobold"
)

// TickGrammar constrains one step of off-screen progress.
//
// Deliberately small. A tick runs once per active goal, and the world may hold many, so on a
// sequential server every extra token is multiplied by however many things are moving.
const TickGrammar = `root ::= "{" ws "\"event\":" ws prose "," ws "\"short_term_goal\":" ws prose "," ws "\"goal_status\":" ws status "," ws "\"next_step\":" ws prose "," ws "\"involves_player\":" ws bool ws "}"
status ::= "\"active\"" | "\"blocked\"" | "\"achieved\"" | "\"abandoned\""
bool   ::= "true" | "false"
prose  ::= "\"" [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""
ws     ::= [ \t\n]*`

// TickKind distinguishes what is being advanced.
const (
	TickNPC     = "character"
	TickFaction = "faction"
)

// TickInput is one entity's situation at the moment time passes.
type TickInput struct {
	NarrativeLang string
	Canon         string

	Kind string // TickNPC or TickFaction
	Name string
	// Description is the persona for a character, or the ideology for a faction.
	Description string

	LongTermGoal  string
	ShortTermGoal string
	GoalStatus    string
	NextStep      string

	// Others names the rest of the world, so a tick can involve someone real rather than
	// inventing a new character off-screen where the player cannot object.
	Others []string
	// PlayerName lets the model say whether the player was caught up in it.
	PlayerName string
	// Elapsed describes how much time passed, in the fiction.
	Elapsed string
	// Recent is what this entity already tried, most recent first.
	//
	// Measured: without it, five consecutive ticks on the same goal produced the same beat
	// five times — Torvin cornering the same caravan master in the same stables — because
	// each tick saw an identical situation and reached the identical conclusion. A world
	// that loops is not a world that moves.
	Recent []string
}

// TickResult is one step of progress.
type TickResult struct {
	// Event is what happened, in one sentence. It becomes a fact witnessed by this entity
	// and NOT by the player, which is the whole point: the world moves unobserved.
	Event         string `json:"event"`
	ShortTermGoal string `json:"short_term_goal"`
	GoalStatus    string `json:"goal_status"`
	NextStep      string `json:"next_step"`
	// InvolvesPlayer marks an event the player would plausibly have noticed, which makes
	// them a witness too.
	InvolvesPlayer bool `json:"involves_player"`
}

// Tick advances one goal while the player is elsewhere.
type Tick struct {
	client *kobold.Client
}

// NewTick builds the agent.
func NewTick(client *kobold.Client) *Tick { return &Tick{client: client} }

const tickSystem = `Time has passed in a tabletop roleplaying game, and the player was not there.

Advance this character or faction by ONE plausible step toward what they want. Small and
concrete: a conversation, a refusal, a discovery, a setback. Not a chapter — one beat.

They may fail. A goal that goes nowhere is often better than one that advances, and a
"blocked" status is a perfectly good outcome.

If you are told what they already tried, do NOT repeat it. Something that failed once fails
the same way twice: they must try a different angle, give up on that route, or be forced to
by what happened.

Only involve characters from the list you are given. Never invent new people.
Set "involves_player" to true only if the player would plainly have noticed this happening.

Then state where that leaves them: their next short-term goal, its status, and their next move.

Reply with JSON only.`

// Advance runs one tick.
func (tk *Tick) Advance(ctx context.Context, in TickInput) (TickResult, error) {
	out, err := tk.client.Chat(ctx, kobold.ChatRequest{
		Messages: []kobold.Message{
			{Role: kobold.RoleSystem, Content: tk.systemPrompt(in)},
			{Role: kobold.RoleUser, Content: tk.situation(in)},
		},
		MaxTokens: 250,
		// Some variety, since a predictable world is not much of a world, but not so much
		// that goals wander.
		Temperature: 0.6,
		Grammar:     TickGrammar,
	})
	if err != nil {
		return TickResult{}, err
	}
	return parseTick(out)
}

// parseTick decodes and validates a tick.
func parseTick(out string) (TickResult, error) {
	var r TickResult
	if err := json.Unmarshal([]byte(extractJSON(out)), &r); err != nil {
		return TickResult{}, fmt.Errorf("decoding tick: %w", err)
	}

	r.Event = strings.TrimSpace(r.Event)
	if r.Event == "" {
		return TickResult{}, fmt.Errorf("tick produced no event")
	}
	r.ShortTermGoal = strings.TrimSpace(r.ShortTermGoal)
	r.NextStep = strings.TrimSpace(r.NextStep)

	switch r.GoalStatus {
	case "active", "blocked", "achieved", "abandoned":
	default:
		// An unrecognised status leaves the goal where it was rather than guessing.
		r.GoalStatus = ""
	}
	return r, nil
}

func (tk *Tick) systemPrompt(in TickInput) string {
	cast := append([]string{}, in.Others...)
	if in.PlayerName != "" {
		cast = append(cast, in.PlayerName+" (the player)")
	}
	return join(
		tickSystem,
		section("World", in.Canon),
		section("Who exists", strings.Join(cast, ", ")),
		languageDirective(in.NarrativeLang),
	)
}

func (tk *Tick) situation(in TickInput) string {
	var b strings.Builder
	kind := "character"
	if in.Kind == TickFaction {
		kind = "faction"
	}
	fmt.Fprintf(&b, "The %s: %s\n", kind, in.Name)
	if in.Description != "" {
		fmt.Fprintf(&b, "%s\n", in.Description)
	}
	if in.LongTermGoal != "" {
		fmt.Fprintf(&b, "Wants above all: %s\n", in.LongTermGoal)
	}
	if in.ShortTermGoal != "" {
		status := in.GoalStatus
		if status == "" {
			status = "active"
		}
		fmt.Fprintf(&b, "Working on: %s (%s)\n", in.ShortTermGoal, status)
	}
	if in.NextStep != "" {
		fmt.Fprintf(&b, "Was about to: %s\n", in.NextStep)
	}
	if len(in.Recent) > 0 {
		b.WriteString("\nAlready tried, most recent first:\n")
		for _, r := range in.Recent {
			fmt.Fprintf(&b, "- %s\n", r)
		}
	}
	if in.Elapsed != "" {
		fmt.Fprintf(&b, "\n%s has passed.", in.Elapsed)
	}
	return b.String()
}
