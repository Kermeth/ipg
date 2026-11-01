package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/kobold"
)

// Planner decides what a scene is FOR, and what the world means to do in it.
//
// It is the first agent in this app that is asked to look forward. Every other one answers a
// question about right now: the router classifies a line, the referee prices an action, the
// Director picks one move for one beat, the chronicler reads a scene that is already over.
// That is why the world could never build toward anything — nothing anywhere held an
// intention, so a scene was whatever the last five minutes had made of it.
//
// It runs at the SCENE CLOSE, in its own queue slot, after the opening beat has been written.
// That placement is most of what makes it affordable: the opening streams, so the player is
// reading a paragraph while this generates, and the several seconds it costs land where the
// player is already occupied rather than in the middle of a turn.
//
// What it must NOT do is decide consequences. The referee commits to a branch for every band
// at the dice, from the tags as they are then; a plan that priced them three beats early would
// be arithmetic against a world that has since moved. It also must not schedule beats — that
// would compete with AllowedMovesFor and PatienceLimit, and when two systems decide pacing,
// one wins silently.
type Planner struct {
	client *kobold.Client
	// MaxTokens covers an intent, an ends-when and MaxPlanSteps steps. Generous rather than
	// tight, because this is the one agent whose arrays are the whole answer and a truncated
	// plan is indistinguishable from a scene that never got one.
	MaxTokens int
	// Temperature is the Director's, for the Director's reason: choosing what a scene is about
	// is a choice among legitimate options, and a world that always plans the same thing for
	// the same situation is the monotony this exists to break.
	Temperature float64
}

// NewPlanner builds the agent.
func NewPlanner(client *kobold.Client) *Planner {
	return &Planner{client: client, MaxTokens: 320, Temperature: 0.4}
}

// MaxPlanSteps is how many things the world may mean to do in one scene.
//
// Four, matching MaxPressures and MaxObjectives, and for their reason: these render into the
// Director's prompt on EVERY narrated beat, so this is a prompt budget before it is a
// statement about how complicated a scene may be. It is also about as many intentions as a
// scene can carry before none of them is the point.
const MaxPlanSteps = 4

// WorldHandle is the actor of a step nobody attempts: a door gives, a tide comes in, a lamp
// gutters.
//
// An explicit handle rather than an empty string, which is StayHandle's finding and the
// referee's: a model given "leave it blank if nobody" answers blank for everything, and a
// model given a NAME for the empty case uses it when it means it. It is also what stops the
// grammar needing an empty alternative in the actor rule.
const WorldHandle = "world"

// PlanPerson is somebody a step may be about, offered under a short handle.
//
// The referee's SceneEntity arrangement: a model handed a store id answers with something that
// looks like one and is not, and a model handed a bare name answers with a name the cast does
// not hold. A handle can be checked against a list.
type PlanPerson struct {
	Handle string
	Name   string
	// Wants is their short-term goal in a few words, when they have one. The whole reason to
	// plan around a person rather than around the room.
	Wants string
}

// PlanInput is everything the planner sees.
type PlanInput struct {
	NarrativeLang string
	CharacterName string
	// Brief is the campaign in a line or two.
	Brief string
	// Canon is the budgeted authored block: the standing truths of this world.
	Canon string
	// Summary is the scene that just ended, in the chronicler's words. NOT the transcript —
	// the historian's rule, and this agent has no business re-reading beats that have already
	// been folded into a sentence.
	Summary string
	// Place is where the next scene is, as agents.PlaceBlock renders it.
	Place string
	// People are who is expected to be there.
	People []PlanPerson
	// Objectives are what the PLAYER is working on, as the Narrator sees them: words, never
	// numbers. A plan that serves none of them is a plan for a different campaign.
	Objectives string
	// Threat is what is on its way, by name and description. Deliberately WITHOUT its clock —
	// see the doc on Plan.
	Threat string
	// Pace is how hard this scene is allowed to press, already decided by Go.
	Pace string
	// Arc is where the campaign is in its own shape: the spine's premise and the stage it is
	// currently in. Empty for a campaign with no spine, which is every one written before arcs
	// existed and any whose author never composed one.
	//
	// It is what stops a scene plan serving the last five minutes instead of the campaign — the
	// summary says what just happened, and this says what it is all for.
	Arc string
	// Current is the plan being revised, empty on a first pass.
	Current string
	// Happened is what the player did that made a revision worth paying for, empty on a first
	// pass.
	Happened string
}

// PlannedStep is one thing the world means to do.
type PlannedStep struct {
	// Actor is a handle from PlanInput.People, or WorldHandle.
	Actor  string `json:"actor"`
	Intent string `json:"intent"`
	// Attempt marks a step that can FAIL. It is the field M11 reads: a step with this set, an
	// actor who is present, and a beat on which the player did not roll becomes a real check
	// with the NPC holding the dice.
	Attempt bool `json:"attempt"`
}

// ScenePlan is the planner's answer.
type ScenePlan struct {
	Intent   string        `json:"intent"`
	EndsWhen string        `json:"endsWhen"`
	Steps    []PlannedStep `json:"steps"`
}

// Plan writes the plan for a scene that is about to be played.
func (p *Planner) Plan(ctx context.Context, in PlanInput) (ScenePlan, error) {
	return p.pass(ctx, in, planTask)
}

// Replan rewrites a plan the scene has walked away from.
//
// The same agent with a second task string, which is the loremaster's arrangement and its
// reason: inventing from nothing and revising against something already written are different
// instructions over identical context, and two agents would be two copies of that context.
func (p *Planner) Replan(ctx context.Context, in PlanInput) (ScenePlan, error) {
	return p.pass(ctx, in, replanTask)
}

const plannerSystem = `You plan one scene of a tabletop roleplaying game, from the WORLD's side.

You are not the narrator and you never say what the player character does. You decide what
this scene is for, what would bring it to an end, and the few things the world and the people
in it are trying to do while it runs.

A step is one clear intention in a handful of words: what somebody wants to happen. Steps are
not a script and not an order of events — the player will cut across them, and that is the
point of playing.

Reply with JSON only.`

const planTask = `Produce "intent", "endsWhen" and "steps" for the scene that is beginning.

"intent" is one sentence: what this scene is FOR, from the world's side.
"endsWhen" is one sentence: what would make it over.
"steps" is up to four things somebody means to do. Give each one an actor and mark "attempt"
true when it is something they could FAIL at — pressing a demand, forcing a door, lying well.
Something that simply happens is not an attempt.

Use what the people here want. A plan that ignores them is a plan any scene could have had.`

const replanTask = `The scene has moved away from the plan below. Produce a replacement.

Keep "intent" if it still describes what this scene is for, and rewrite it if it does not.
"steps" should be what is worth doing NOW — drop what the player has settled or walked away
from, keep what is still live, and add what the last few beats have made possible.

Do not re-plan what already happened.`

func (p *Planner) pass(ctx context.Context, in PlanInput, task string) (ScenePlan, error) {
	out, err := p.client.Chat(ctx, kobold.ChatRequest{
		Messages: []kobold.Message{
			{Role: kobold.RoleSystem, Content: p.systemPrompt(in, task)},
			{Role: kobold.RoleUser, Content: in.userMessage()},
		},
		MaxTokens:   p.MaxTokens,
		Temperature: p.Temperature,
		Grammar:     PlanGrammar(in.People),
	})
	if err != nil {
		return ScenePlan{}, err
	}
	return ParsePlan(out, in.People)
}

func (p *Planner) systemPrompt(in PlanInput, task string) string {
	var people strings.Builder
	for _, person := range in.People {
		fmt.Fprintf(&people, "- %s (actor: %s)", person.Name, person.Handle)
		if person.Wants != "" {
			fmt.Fprintf(&people, " — wants: %s", person.Wants)
		}
		people.WriteString("\n")
	}
	fmt.Fprintf(&people, "- the world itself, for something nobody does (actor: %s)", WorldHandle)

	return join(
		plannerSystem,
		section("The campaign", strings.TrimSpace(in.Brief)),
		section("What is true of this world", in.Canon),
		section("The scene that just ended", in.Summary),
		section("Where this one happens", in.Place),
		section("Who is expected to be there", people.String()),
		section("What "+in.CharacterName+" is working on", in.Objectives),
		section("What is coming", in.Threat),
		section("What this campaign is about", in.Arc),
		section("How hard this scene may press", paceNote(in.Pace)),
		section("The plan so far", in.Current),
		section("What has happened since", in.Happened),
		task,
		// The reader's and the loremaster's split: slugs and handles are mechanics and stay
		// English, everything a person reads does not. Last, where a small model weights it
		// most.
		"Write \"intent\", \"endsWhen\" and every step's \"intent\" in "+
			LanguageName(in.NarrativeLang)+". Keep every \"actor\" exactly as it is written above.",
	)
}

// paceNote turns the scene's pace into an instruction about pressure, without letting it
// become an instruction about how many beats anything takes.
//
// The pace already constrains what the Director may DO through AllowedMovesFor. This is only
// so a plan for a calm scene does not consist of four disasters the pacing rule will then
// refuse to let anybody enact.
func paceNote(pace string) string {
	switch pace {
	case "":
		return ""
	case PaceCalm:
		return "calm: the world is not pressing. Plan small, ordinary intentions."
	case PacePressing:
		return "pressing: something is being forced. Plan intentions with teeth."
	default:
		return pace
	}
}

func (in PlanInput) userMessage() string {
	if strings.TrimSpace(in.Happened) != "" {
		return "Replan the scene."
	}
	return "Plan the scene."
}

// PlanGrammar constrains the answer to an intent, an ends-when, and steps whose actors are
// handles that exist.
//
// SPACED, which is the exception this codebase has measured twice — the plot checker and the
// loremaster's rules pass — and it is the same risk both times. Straight after `[` the cheapest
// continuation is `]`, so a compact grammar biases a small model toward the empty list; for a
// checker that means silently finding nothing, and here it means a plan with no steps in it,
// which is a scene with no plan wearing one. The steps array is exactly that shape.
//
// The actor rule enumerates the handles for this one call, AllowedMoves' discipline: a step
// about somebody who is not there is UNEMITTABLE rather than merely discouraged. WorldHandle is
// always in the list, so the rule is never empty even in a room with nobody in it.
//
// `attempt` is a bare true/false rather than a string, so the model cannot answer "yes".
func PlanGrammar(people []PlanPerson) string {
	handles := make([]string, 0, len(people)+1)
	for _, person := range people {
		if person.Handle != "" {
			handles = append(handles, `"\"`+person.Handle+`\""`)
		}
	}
	handles = append(handles, `"\"`+WorldHandle+`\""`)

	return `root  ::= "{" ws "\"intent\":" ws prose "," ws "\"endsWhen\":" ws prose "," ws "\"steps\":" ws steps ws "}"
steps ::= "[" ws (step (ws "," ws step)*)? ws "]"
step  ::= "{" ws "\"actor\":" ws actor "," ws "\"intent\":" ws prose "," ws "\"attempt\":" ws bool ws "}"
actor ::= ` + strings.Join(handles, " | ") + `
bool  ::= "true" | "false"
prose ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""
ws    ::= [ \t\n]*`
}

// ParsePlan decodes and validates a plan.
//
// Exported so the unit tests exercise the live path's own validation. Everything is checked as
// though no grammar had been applied, because a grammar KoboldCpp cannot parse is discarded
// with no error and generation then runs completely unconstrained.
func ParsePlan(out string, people []PlanPerson) (ScenePlan, error) {
	var plan ScenePlan
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &plan); err != nil {
		return ScenePlan{}, apperr.New(apperr.CodeKoboldBadResponse, "plan unreadable: %v", err)
	}
	plan.Intent = strings.TrimSpace(plan.Intent)
	plan.EndsWhen = strings.TrimSpace(plan.EndsWhen)

	known := map[string]bool{WorldHandle: true}
	for _, person := range people {
		if person.Handle != "" {
			known[person.Handle] = true
		}
	}

	steps := make([]PlannedStep, 0, len(plan.Steps))
	for _, step := range plan.Steps {
		step.Intent = strings.TrimSpace(step.Intent)
		step.Actor = strings.TrimSpace(step.Actor)
		if step.Intent == "" {
			continue
		}
		// An actor nobody matches becomes the world's, rather than being dropped. The intention
		// is still a real thing that could happen in this scene; what is wrong with it is only
		// the name attached, and a step the world owns is the honest reading of "something
		// happens and we do not know who does it".
		if !known[step.Actor] {
			step.Actor = WorldHandle
		}
		// Nobody to hold the dice. The store enforces this too, because it is the column M11
		// branches on and a check with no attempter is not a check.
		if step.Actor == WorldHandle {
			step.Attempt = false
		}
		steps = append(steps, step)
		if len(steps) == MaxPlanSteps {
			break
		}
	}
	plan.Steps = steps

	// An answer with nothing in it is not a plan. Reported as an error rather than returned
	// empty, so the caller logs it against the agent rather than writing a row that says this
	// scene is about nothing — which is exactly what a scene with no plan already looks like,
	// and the two must stay distinguishable.
	if plan.Intent == "" && len(plan.Steps) == 0 {
		return ScenePlan{}, apperr.New(apperr.CodeKoboldBadResponse, "the plan is empty")
	}
	return plan, nil
}
