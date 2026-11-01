package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"ipg/internal/kobold"
	"ipg/internal/rules"
)

// Director chooses what the world does next, from a list Go hands it.
//
// It exists because the Narrator, told to describe what happens in response to the player,
// did exactly that and nothing more. Pacing cannot be prompted for in the abstract — "vary
// the tension" means nothing to a small model — but choosing one move out of six is a
// classification, which is the one thing a small model does reliably. Hence the shape: this
// agent is the router with a different vocabulary, and it costs about as much.
//
// It never decides WHETHER to press. That is the pacing rule in AllowedMoves, which is Go's,
// for the same reason the dice are.
type Director struct {
	client *kobold.Client
	// MaxTokens is small on purpose: the answer is three short fields.
	//
	// 64 rather than 48, and the extra sixteen are not for the step handle — they are because
	// `show-a-sign-of-an-approaching-threat` is ten tokens of move slug on its own and this
	// agent does NOT run closeJSON, so a truncated answer falls through to FallbackMove and
	// looks exactly like a world that never presses and a plan that never advances. Cheap
	// insurance against a failure that is invisible in the aggregate.
	MaxTokens int
	// Temperature is low but not near-zero like the router's. Routing is a judgement that
	// should not vary run to run; which of five legitimate moves to make is a choice, and a
	// scene where the same situation always produces the same beat is the monotony this is
	// meant to break.
	Temperature float64
}

// NewDirector builds the agent.
func NewDirector(client *kobold.Client) *Director {
	return &Director{client: client, MaxTokens: 64, Temperature: 0.4}
}

// DirectorInput is one beat's worth of context.
type DirectorInput struct {
	NarrativeLang string
	// CharacterName is the player's, named rather than pronouned, like every other prompt here.
	CharacterName string
	// Pressures is the same block the Narrator gets: who is here and what they want. It is the
	// raw material for most of the moves, so choosing without it produces generic beats.
	Pressures string
	// Present are the names a move may be aimed at, and the names one of whom may answer.
	Present []string
	// MayVoice is whether anyone is allowed to answer aloud this beat at all.
	//
	// Go's decision, not the model's, and the same shape as AllowedMoves: a spontaneous reply
	// is a second generation on a sequential server, so how OFTEN one may happen is a budget
	// and a pacing rule rather than a judgement about this sentence. False also drops the
	// speaker question out of the prompt entirely, because a question whose only correct
	// answer is "nobody" is a question a small model will answer wrongly.
	MayVoice bool
	// Band is the outcome key this beat follows: "miss", "partial", "full", or "none".
	Band string
	// Outcome is the roll readout, when there was one.
	Outcome string
	// Intent is what this scene is FOR, in the planner's one sentence. Empty when the scene has
	// no plan, which is every campaign written before plans existed and every close where the
	// model was unreachable.
	Intent string
	// Steps are the open steps of that plan, offered as handles.
	//
	// The move vocabulary is HOW the world presses; a step is what the pressure is ABOUT, and
	// the two are orthogonal — which is why this is a third field rather than a replacement for
	// the move. All the measured reliability in this agent lives in the move, and none of it is
	// disturbed by asking one more question beside it.
	Steps []DirectorStep
	// Recent are the moves already made in this scene, most recent first.
	Recent []string
	// History is the tail of the transcript.
	History []Exchange
	// PlayerInput is what the player just typed.
	PlayerInput string
	// Seed and Turn make the fallback deterministic, so a campaign with an unreachable model
	// still replays identically.
	Seed uint64
	Turn int
}

// Beat is the Director's answer.
type Beat struct {
	Move string `json:"move"`
	// Target is who the move is aimed at, empty when it is aimed at the situation.
	Target string `json:"target"`
	// Speaker is the one person who answers the player out loud this beat, empty when nobody
	// does — which is most beats, and must stay most beats.
	//
	// A separate field rather than a reuse of Target, because the two genuinely differ: a move
	// can land on a locked door while the woman beside it is the one who has something to say,
	// and a move can land on someone who says nothing at all. Reusing Target would have made
	// every aimed beat a talking beat.
	//
	// It costs nothing to ask. The Director is already one grammar-constrained call of a few
	// dozen tokens with the pressures and the cast in front of it, which is exactly the
	// context this question needs; the alternative was a call of its own for one name.
	Speaker string `json:"speaker"`
	// Step is the plan step this beat advances, empty when it advances none.
	//
	// Answered as a handle and validated back to one; NoStepHandle comes back as empty, which
	// is the honest and common answer — most beats are about what the player just did rather
	// than about what the world had in mind.
	Step string `json:"step"`
}

// DirectorStep is one open step of the scene's plan, offered under a handle.
type DirectorStep struct {
	Handle string
	// Who is the actor's name, or empty for something nobody does.
	Who string
	// Intent is the one clause the planner wrote.
	Intent string
}

// NoStepHandle is the answer for a beat that advances nothing in the plan.
//
// A HANDLE rather than an empty string, which is StayHandle's finding and the one this codebase
// has now made four times: `""` is the cheapest continuation straight after a key, so an empty
// alternative is not a neutral option but a thumb on the scale. Every answer costs the same two
// characters, and the model chooses between steps rather than deciding whether to answer.
const NoStepHandle = "s0"

// Choose picks the beat.
//
// Returns a usable Beat even on failure — the deterministic fallback — alongside the error,
// so a caller may ignore the error entirely and still narrate. A turn must never fail because
// the world could not decide how to press.
func (d *Director) Choose(ctx context.Context, in DirectorInput, allowed []string) (Beat, error) {
	fallback := Beat{Move: FallbackMove(allowed, in.Seed, in.Turn)}
	if len(allowed) == 0 {
		return fallback, nil
	}

	out, err := d.client.Chat(ctx, kobold.ChatRequest{
		Messages: []kobold.Message{
			{Role: kobold.RoleSystem, Content: d.systemPrompt(in, allowed)},
			{Role: kobold.RoleUser, Content: in.PlayerInput},
		},
		MaxTokens:   d.MaxTokens,
		Temperature: d.Temperature,
		Grammar:     DirectorGrammar(allowed, in.MayVoice, in.Steps),
	})
	if err != nil {
		return fallback, err
	}

	// The grammar can fail silently, so the answer is untrusted text even though the grammar
	// made the wrong answer unemittable.
	var parsed Beat
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &parsed); err != nil {
		return fallback, nil
	}
	parsed.Move = strings.TrimSpace(parsed.Move)
	if !KnownMove(parsed.Move) || !slices.Contains(allowed, parsed.Move) {
		return fallback, nil
	}
	// A target nobody present matches is dropped rather than passed on: the Narrator would
	// otherwise be told to press someone who is not in the room.
	parsed.Target = strings.TrimSpace(parsed.Target)
	if parsed.Target != "" && !containsFold(in.Present, parsed.Target) {
		parsed.Target = ""
	}
	// The speaker is held to the same rule, harder. A target nobody matches costs a beat its
	// aim; a SPEAKER nobody matches would be a second model call generating a digest for a
	// person who does not exist, and a row in the transcript signed by them. Unlike the
	// router's npc_talk, an invented name here is not promoted to a walk-on: nobody asked for
	// this line, so an unusable name means the beat simply has no answer in it.
	parsed.Speaker = strings.TrimSpace(parsed.Speaker)
	if !in.MayVoice || !containsFold(in.Present, parsed.Speaker) {
		parsed.Speaker = ""
	}
	// The step is held to the same rule as the target and the speaker: a handle nothing matches
	// becomes no step at all. NoStepHandle resolves to empty here, which is the same answer and
	// deliberately indistinguishable downstream — "this beat was about something else" and
	// "this beat named a step that does not exist" are one outcome, because in both the plan
	// did not move.
	parsed.Step = strings.TrimSpace(parsed.Step)
	if !knownStep(in.Steps, parsed.Step) {
		parsed.Step = ""
	}
	// A voiced move with nobody to voice it cannot be made by anyone — see Move.Voiced. The
	// grammar should already have made this unreachable, since WorldMoves narrows the set
	// whenever nobody may answer; it is caught here because a grammar KoboldCpp cannot parse
	// is discarded silently, and because the Director may name nobody even when it could have.
	if parsed.Speaker == "" && VoicedMove(parsed.Move) {
		// The step goes with the move it was chosen to fit. `step` is generated FIRST, so the
		// move was picked to serve it — but the move being replaced by a deterministic fallback
		// means nothing here is enacting that step any more, and a beat that claims to have
		// advanced one it did not is worse for the pacing history than one that claims nothing.
		return Beat{Move: FallbackMove(WorldMoves(allowed), in.Seed, in.Turn), Target: parsed.Target}, nil
	}
	return parsed, nil
}

const directorSystem = `You decide what the WORLD does next in one beat of a tabletop roleplaying game.

You do not narrate and you do not decide what the player character does. You choose one move
from the list below — the one that costs the player the most interesting thing right now — and
say who it lands on.

Pick the move that uses what the people here want. A move that ignores them is a move any
scene could have made.

Reply with JSON only.`

func (d *Director) systemPrompt(in DirectorInput, allowed []string) string {
	var moves strings.Builder
	for _, slug := range allowed {
		m, ok := localizedMove(slug, in.NarrativeLang)
		if !ok {
			continue
		}
		fmt.Fprintf(&moves, "- %s: %s\n", slug, m.Gloss)
	}

	recent := ""
	if names := knownRecent(in.Recent); len(names) > 0 {
		// The tick agent proves the point: without being told what was just tried, five ticks
		// produced the same beat five times.
		recent = "Already made in this scene, most recent first: " + strings.Join(names, ", ") +
			".\nDo not repeat the most recent one."
	}

	outcome := in.Outcome
	if outcome == "" {
		outcome = "No dice were thrown this turn."
	}

	return join(
		directorSystem,
		section("Moves you may make", strings.TrimRight(moves.String(), "\n")),
		section("Who is here", presentList(in.Present, in.CharacterName)),
		section("Who answers out loud", speakerQuestion(in)),
		section("What they want", in.Pressures),
		section("What just happened", outcome),
		section("Recent beats", recent),
		// The plan LAST, with its rule under the list rather than over it. That position is
		// wayfinderRule's measurement: the same words above the candidates read the arrival
		// wrong three runs out of three, and this is the same shape — a short list of handles
		// with one instruction about how to choose between them.
		section("What this scene is for", in.Intent),
		section("What the world means to do", stepList(in.Steps)),
		// No language directive: the answer is a slug and two handles, all of which stay in the
		// language the cast is stored in whatever the campaign narrates in.
	)
}

// speakerQuestion asks for the one person who answers aloud, and spends most of its words
// arguing for nobody.
//
// The bias has to be pushed hard in that direction. A model asked "who speaks?" with four
// names in front of it picks one every single time, and a cast that comments on everything the
// player does is both a second five-second generation per turn and a world of people who
// cannot keep quiet. Speech is for when somebody has a reason: they were addressed, they were
// hurt, they want something that is walking away.
//
// It renders to nothing when Go has already decided nobody may answer, so the question is
// absent rather than asked-and-refused; see DirectorInput.MayVoice.
func speakerQuestion(in DirectorInput) string {
	if !in.MayVoice || len(in.Present) == 0 {
		return ""
	}
	return "Usually nobody: leave speaker empty. " + in.CharacterName +
		" is not owed an answer, and people who comment on everything are not people.\n" +
		"Name one of " + strings.Join(in.Present, ", ") + " as speaker ONLY if they have a " +
		"reason to open their mouth right now — they were spoken to, something was just done " +
		"to them, or what they want is about to walk out of the room."
}

// stepList offers the open steps and says how to choose between them.
//
// It renders to nothing when there is no plan, so a campaign without one gets the prompt this
// agent has always had, byte for byte — which is what keeps every measurement in
// director_live_test.go and register_live_test.go standing.
//
// The rule is UNDER the list, wayfinderRule's measured position. It also says plainly that most
// beats advance nothing: the same bias that made the speaker question need a paragraph arguing
// for silence applies here, because a model shown four intentions and asked which one this beat
// serves will always find one.
func stepList(steps []DirectorStep) string {
	if len(steps) == 0 {
		return ""
	}
	var b strings.Builder
	for _, step := range steps {
		who := step.Who
		if who == "" {
			who = "the world"
		}
		fmt.Fprintf(&b, "- %s: %s — %s\n", step.Handle, who, step.Intent)
	}
	fmt.Fprintf(&b, "- %s: none of these\n", NoStepHandle)
	b.WriteString("\nSet step to one of these handles. Answer " + NoStepHandle +
		" unless the move you chose genuinely carries that intention forward — most beats " +
		"answer what the player just did, and the plan waits.")
	return b.String()
}

// knownStep reports whether a handle names a step that was offered. NoStepHandle and the empty
// string are both "no step", which is why neither is in the list.
func knownStep(steps []DirectorStep, handle string) bool {
	if handle == "" || handle == NoStepHandle {
		return false
	}
	for _, step := range steps {
		if step.Handle == handle {
			return true
		}
	}
	return false
}

// presentList names who a move may be aimed at, and says plainly that it may be aimed at
// nobody — otherwise every beat acquires a target whether or not one makes sense.
func presentList(present []string, playerName string) string {
	if len(present) == 0 {
		return "Only " + playerName + ". Leave the target empty."
	}
	return strings.Join(present, ", ") +
		".\nSet target to one of these names, or leave it empty to aim at the situation."
}

// knownRecent filters out the empty and unrecognised slugs — NPC turns, and turns recorded
// before the Director existed — so the prompt lists beats rather than blanks.
func knownRecent(recent []string) []string {
	out := make([]string, 0, len(recent))
	for _, slug := range recent {
		if KnownMove(slug) {
			out = append(out, slug)
		}
	}
	return out
}

// DirectorGrammar enumerates exactly the moves Go allowed.
//
// Built per call rather than declared once, so the pacing rule is enforced by the grammar and
// not merely requested in the prompt: a move outside the allowed set is unemittable. The
// answer is still validated afterwards, because a grammar KoboldCpp cannot parse is discarded
// and generation then runs completely unconstrained with no error.
//
// Compact, no whitespace rule, positive classes only — see grammar.go for why all three
// matter.
// The speaker field is omitted entirely when nobody may answer, rather than being present and
// required to be empty. An unemittable field is the same guarantee as an unemittable move, and
// it keeps the answer as short as it was before this question existed on the turns — the great
// majority — where the question does not apply.
// The step field is omitted entirely when the scene has no plan, exactly as the speaker field
// is when nobody may answer, and for the identical reason: with no plan the prompt and the
// grammar are byte-for-byte what this agent has always sent, so every measurement taken on it
// still holds.
//
// It is generated FIRST, before the move, and that ordering is the feature rather than a
// detail. Key order in a grammar is generation order — premise.go measured a title generated
// before the premise it compresses coming back empty twelve times out of twelve — so a move
// chosen after a step is a move chosen TO SERVE that step, which is the whole point of having
// a plan. Choosing the move first and then asking which intention it happened to advance would
// be a plan that explains beats rather than one that drives them.
func DirectorGrammar(allowed []string, mayVoice bool, steps []DirectorStep) string {
	if len(allowed) == 0 {
		return ""
	}
	quoted := make([]string, 0, len(allowed))
	for _, slug := range allowed {
		quoted = append(quoted, `"`+slug+`"`)
	}

	fields := ``
	rules := ``
	if len(steps) > 0 {
		handles := make([]string, 0, len(steps)+1)
		for _, step := range steps {
			handles = append(handles, `"`+step.Handle+`"`)
		}
		// NoStepHandle is in the enumeration rather than being an empty alternative. See its
		// own doc: an empty alternative is a thumb on the scale, not a neutral option.
		handles = append(handles, `"`+NoStepHandle+`"`)
		fields = `"\"step\":\"" step "\","`
		rules = `
step ::= ` + strings.Join(handles, " | ")
	}

	root := `root ::= "{" ` + fields + ` "\"move\":\"" move "\",\"target\":\"" name "\"}"`
	if mayVoice {
		root = `root ::= "{" ` + fields + ` "\"move\":\"" move "\",\"target\":\"" name "\",\"speaker\":\"" name "\"}"`
	}
	return root + `
move ::= ` + strings.Join(quoted, " | ") + `
name ::= [a-zA-Z0-9- ]*` + rules
}

// FallbackMove picks a beat without the model.
//
// Deterministic from (seed, turn), like every roll: an unreachable model must not make a
// campaign unreplayable, and two runs of the same campaign must not diverge because one of
// them happened to have KoboldCpp running. Prefers the quiet move when it is allowed —
// pressing hard is a decision, and nobody made one.
func FallbackMove(allowed []string, seed uint64, turn int) string {
	if len(allowed) == 0 {
		return ""
	}
	if slices.Contains(allowed, QuietMove) {
		return QuietMove
	}
	return allowed[rules.NewRNG(seed, turn).IntN(len(allowed))]
}
