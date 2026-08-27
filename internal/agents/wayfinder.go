package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/kobold"
)

// Wayfinder answers one question about a beat that has already been written: does the player
// character end it somewhere else on the map.
//
// It exists because a scene's place could only ever be changed by the player clicking Travel,
// so a Narrator that walked them down into the cellar left the rail — and every roll made
// afterwards — in the taproom. Nothing in a narrated beat carries structure: the Narrator
// streams prose, and the Director runs BEFORE it and so cannot report where the paragraph
// ended up. Somebody has to read the finished text.
//
// Go reads it first. A name scan decides whether this agent runs at all, so the call happens
// only on the beats that name somewhere else — the same split as AllowedMoves and voiceSlots:
// Go decides whether the question is worth asking, the model only answers it. That gate is
// what keeps a second per turn off the most common turn in the game, and it is also why the
// prompt can be this narrow: the candidates are already known to be named in the text.
//
// The question the scan cannot answer is the one this asks. A place in the prose is not a
// place they went: "the road to Ashfall Keep is closed" and "she was born in the Drowned Crow"
// both name somewhere nobody moved to, and moving the scene on either would put that room's
// conditions on every roll made until the player noticed — rules.PlaceRiders applies them
// whether or not any agent mentions them.
type Wayfinder struct {
	client *kobold.Client
	// MaxTokens is tiny: the answer is one handle.
	MaxTokens int
	// Temperature is near-deterministic, like the router's. This is a reading of a paragraph
	// that has already been written, not a choice about what happens next, so the same
	// paragraph must not move the scene on one run and leave it on the next.
	Temperature float64
}

// NewWayfinder builds the agent.
func NewWayfinder(client *kobold.Client) *Wayfinder {
	return &Wayfinder{client: client, MaxTokens: 24, Temperature: 0.1}
}

// StayHandle is the handle for "still where they started", and it is a handle rather than an
// empty string for a measured reason.
//
// The first draft made staying put the empty alternative, on the argument that the cheapest
// continuation after a key is the shortest one — premise.go measures that bias eating whole
// fields — and that here it pointed the safe way. It pointed too far. Every false positive was
// refused correctly, and so was most of the truth: a beat that goes down a stair into a named
// cellar came back as "still in the taproom" on half its runs, and one that crossed a day of
// road and rode in through a gate on ALL of them. An agent that can only answer "nothing
// happened" is the same as no agent, at the cost of a call.
//
// Making staying put a handle of its own is the fix premise.go landed on for the same bias:
// remove the cheap alternative rather than argue with it in words. Every answer now costs the
// same two characters, and the model is choosing between places rather than deciding whether
// to refuse — with the room they are already in on the list as one of them.
const StayHandle = "p0"

// Destination is one place the beat might have moved them to, under the short handle it is
// offered as.
//
// Handles rather than names, exactly as the skill check offers entities as t1. A name goes
// into a GBNF literal, where an apostrophe or a comma in a place called The Traitors Gate is a
// quoting problem in a grammar whose failures are SILENT; a handle is two characters that can
// never be one.
type Destination struct {
	Handle string
	Name   string
	// Description is what the map says the place is, and it is here because a beat and a map
	// do not have to use the same word for the same room. "The basement air is thick with the
	// stench of rotting cabbage" is a paragraph about the Salt Cellar that shares no word with
	// its name; with "brine-cold storage under the tavern, reached by a stair" beside it, the
	// two are obviously one room. Trimmed by the caller — a place's description is authored
	// prose with no length limit on it.
	Description string
}

// WayfinderInput is one written beat and the places it named.
type WayfinderInput struct {
	// CharacterName is the player's, named rather than pronouned like every other prompt
	// here: "they" in a paragraph with four people in it is nobody in particular.
	CharacterName string
	// Here is the name of the place the scene is set in, empty for a scene set nowhere named.
	Here string
	// Candidates are the places the beat mentions, minus the one they are already in. Never
	// empty when this agent runs — an empty list is a call Go should not have made.
	Candidates []Destination
	// Said is the line the player typed, and it is here because prose does not repeat proper
	// nouns. Asked to go down into the Salt Cellar, a real Narrator answered with "the
	// basement air is thick with the stench of rotting cabbage" — a paragraph unmistakably set
	// in that cellar which does not contain its name, or any word of its name.
	//
	// It is what they SAID, never what happened. The paragraph still decides and the prompt
	// says so outright, because a model handed an intention will otherwise honour it, and
	// every "I set out for the keep" would arrive.
	Said string
	// Beat is the narration just written, which is the whole of the evidence.
	Beat string
}

// answer is the wire shape. Its own type because Where returns a handle and nothing else.
type answer struct {
	MovedTo string `json:"moved_to"`
}

// Where returns the handle of the place the beat leaves them in, or "" for still here.
//
// Empty on every failure, and empty is the safe answer: the scene stays where the player last
// put it, which is exactly where it stayed for every milestone before this agent existed.
func (w *Wayfinder) Where(ctx context.Context, in WayfinderInput) (string, error) {
	if len(in.Candidates) == 0 || strings.TrimSpace(in.Beat) == "" {
		return "", nil
	}

	out, err := w.client.Chat(ctx, kobold.ChatRequest{
		Messages: []kobold.Message{
			{Role: kobold.RoleSystem, Content: w.systemPrompt(in)},
			{Role: kobold.RoleUser, Content: in.Beat},
		},
		MaxTokens:   w.MaxTokens,
		Temperature: w.Temperature,
		Grammar:     WayfinderGrammar(in.Candidates),
	})
	if err != nil {
		return "", err
	}

	// The grammar can fail silently, so the answer is untrusted text even though the grammar
	// made every wrong answer unemittable.
	var parsed answer
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &parsed); err != nil {
		return "", nil
	}
	handle := strings.TrimSpace(parsed.MovedTo)
	for _, c := range in.Candidates {
		if c.Handle == handle {
			return handle, nil
		}
	}
	// StayHandle and anything unrecognised are the same answer: the scene does not move.
	return "", nil
}

const wayfinderSystem = `You answer ONE question about a paragraph that has already been
written in a tabletop roleplaying game: where it leaves the character named below.

Reply with JSON only.`

// wayfinderRule is the whole of the judgement, and it is rendered LAST, under the list it
// rules on.
//
// Measured, not chosen. With the same words at the TOP of the prompt and the candidates
// beneath them, a beat that crossed a day of road and rode in through the gate came back as
// "still in the taproom" three runs out of three. The end of a system prompt is where a small
// model weights hardest — the finding that moved OutcomeBlock down beside the aftermath, and
// the position the language directive has held in every prose agent here since M0.
//
// nameSlot is substituted for the player's name. Repeated rather than pronouned, for the
// reason every prompt in this package names them: "they", in a paragraph with four people in
// it, is nobody in particular.
const wayfinderRule = `Answer with the handle of the place ` + nameSlot + ` is standing in once the
paragraph ENDS.

Only a paragraph that shows ` + nameSlot + ` actually going somewhere moves them — arriving,
stepping through, going down, riding in, walking in. A place that is only spoken about,
remembered, pointed at, seen in the distance, or named as somewhere they might go later is NOT
a move, and neither is setting out towards one.

If the paragraph leaves ` + nameSlot + ` where it found them, or somewhere none of these
names, or you are not sure, answer ` + StayHandle + `.`

const nameSlot = "{name}"

func (w *Wayfinder) systemPrompt(in WayfinderInput) string {
	here := in.Here
	if here == "" {
		// A scene set nowhere named, which is every campaign that has never opened the Places
		// tab and every scene recorded before migration 012. Staying put still has to be
		// sayable, so it still needs a line — it just has no name to put on it.
		here = "somewhere the map does not name"
	}

	var places strings.Builder
	// Where they already are, first and as an ordinary option. It is on the list precisely so
	// that not moving is a choice between places rather than a refusal to answer.
	//
	// It has to cover "somewhere the list does not name" as well, and that clause was measured
	// rather than added for completeness. The list is closed — it holds the room they were in
	// plus the places this paragraph mentions — so a beat that leaves them on a ridge looking
	// at a keep a day away makes every option false: they are plainly not in the taproom any
	// more, and the keep is the only other thing on offer. It moved the scene five runs out of
	// five. With this clause, p0 is true again and it moves none.
	fmt.Fprintf(&places, "- %s: %s, or anywhere else these do not name\n", StayHandle, here)
	for _, c := range in.Candidates {
		if c.Description == "" {
			fmt.Fprintf(&places, "- %s: %s\n", c.Handle, c.Name)
			continue
		}
		fmt.Fprintf(&places, "- %s: %s — %s\n", c.Handle, c.Name, c.Description)
	}

	// Labelled as intent and overruled in the same breath. Without the second sentence a model
	// handed "I go down to the cellar" answers the cellar whatever the paragraph did with it.
	said := ""
	if strings.TrimSpace(in.Said) != "" {
		said = in.CharacterName + " said: " + strings.TrimSpace(in.Said) +
			"\nThat is what they meant to do, not what happened. The paragraph decides."
	}

	return join(
		wayfinderSystem,
		section("Who the paragraph is about", in.CharacterName),
		section("Places", strings.TrimRight(places.String(), "\n")),
		section("What they were trying to do", said),
		// The rule goes last, under the places it rules on. See wayfinderRule.
		section("How to answer",
			strings.ReplaceAll(wayfinderRule, nameSlot, in.CharacterName)),
		// No language directive. The answer is a handle, which is the same two characters
		// whatever language the campaign narrates in — the Director's reasoning exactly.
	)
}

// WayfinderGrammar enumerates the handles Go offered, plus staying put.
//
// Built per call, like the Director's: a place the beat never named is unemittable rather than
// merely unlikely, which is the only reason this can be one field of a few tokens.
//
// Every alternative is the same length, which is the point — see StayHandle.
func WayfinderGrammar(candidates []Destination) string {
	if len(candidates) == 0 {
		return ""
	}
	quoted := make([]string, 0, len(candidates)+1)
	quoted = append(quoted, `"`+StayHandle+`"`)
	for _, c := range candidates {
		quoted = append(quoted, `"`+c.Handle+`"`)
	}
	return `root ::= "{\"moved_to\":\"" dest "\"}"
dest ::= ` + strings.Join(quoted, " | ")
}
