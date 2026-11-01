package app

import (
	"context"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/canon"
	"ipg/internal/memory"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// what each prose agent is handed: the situation blocks, the transcript window,
// and the two input structs built from them.
//
// Split out of sessionservice.go, which had grown to 3547 lines. Nothing moved but the
// declarations themselves; SessionService is one type across these files and worldtick.go
// and rollup.go, exactly as CanonService and PlaceService are each spread over two.

// HistoryTurns is how much verbatim transcript enters a prompt, counted in ROWS.
//
// It was 12 for thirteen milestones on the reasoning that the window is 8–16k and canon plus
// tags already claim part of it. True, and never checked against anything: nothing in this app
// measures a prompt, so the number was a guess that then had to stand in for a measurement.
//
// MEASURED against a real campaign's turns and the loaded model's own tokeniser. A turn is
// **58 tokens** on average — p50 62, p90 93, longest 112 — so the whole 12-row window was
// spending about 700 of them. Everything ELSE in the Narrator's prompt, with canon at its full
// CanonBudget, the story pyramid full, four pressures, a card, a place, gear and objectives,
// measures **2722**; the NPC's, with a 700-token digest, **2190**. Against the 12288 the
// reference server reports, and after the 320-token reply cap, that leaves roughly **9200
// tokens of headroom** the transcript was not using. A row count of 12 is not a small window,
// it is a rounding error — and one row is not one beat, so a narrated turn somebody answered
// costs three of them and the player saw four or five exchanges' worth reach the model.
//
// **40 is chosen against the SCENE, which is the unit this window is scoped to.** A scene in
// that campaign ran to 25 turns and one in three was already longer than the old window, so
// the thing the player is looking at was being clipped in the middle rather than at some far
// horizon — and a scene is not summarised until it ENDS, so what fell off the end was not
// summarised, it was gone. 40 rows covers a whole scene of that length with room over.
//
// The cost is bounded by the worst case rather than the mean, and it is now MEASURED rather
// than estimated. TestLivePromptBudget assembles this prompt with every block at its budget and
// 40 rows at the p90, counts it with the loaded model's own tokeniser, and reports it against
// what the server says it can hold: **4433 tokens plus the 320-token reply cap, against 12288 —
// 39% of the window, with 7535 to spare.** The NPC's is 4535 all in. The old arithmetic here
// guessed 6800 and guessed high, because it was adding up numbers the estimator had already
// inflated by a quarter.
//
// So the window is not the constraint and has never been close to it, which is the thing nobody
// could say before. This stays a compile-time constant and the server it meets may not be the
// one it was measured against, so the test is the guard: it fails when the sum stops fitting,
// whatever grew.
//
// A second effect, deliberate: presentAmong scans this same slice, so "who is in the room" now
// means whoever this SCENE has been about rather than whoever the last 12 rows held — which is
// what its doc always claimed. It walks newest-first and stops at its limit, so the extra reach
// fills the remaining slots with people the scene really did involve rather than displacing
// anyone recent.
//
// Anything older than the scene is still the chronicler's job to summarise, not the prompt's
// to carry.
const HistoryTurns = 40

// turnContext is everything one turn needs, assembled once.
//
// A struct because the list had grown to four values plus an error, and the Director needs a
// fifth — who is actually in the scene. Five positional returns of which three are structs is
// a call nobody can read at the call site.
type turnContext struct {
	In       agents.NarratorInput
	Scene    store.Scene
	Campaign store.Campaign
	PC       store.Character
	// Present is the approximation of who is in the scene: whoever spoke in it or was named
	// by it. Carried rather than recomputed because both the pressure block and the Director
	// need the same list, and disagreeing about who is in the room would be worse than either
	// answer alone.
	Present []store.Character
	// Place is where the scene is, or the zero value when it is nowhere named. Carried
	// because resolveCheck needs its riders and the prompt needs its description, and reading
	// it twice would let a place changed mid-turn reach one and not the other.
	Place store.Place
	// Absent is who the player has taken out of this scene (store.SetAbsent), read once and
	// carried for the same reason Present and Place are: the router, the referee and the
	// pressure block must not be able to disagree about who is in the room, and re-reading
	// mid-turn is how they would.
	Absent map[string]bool
	// Cast is every NPC in the campaign, read ONCE for the turn.
	//
	// store.NPCs was read five and six times inside a single Submit — here, again in the turn
	// loop for the router's list, again in resolveCheck, again in walkOn, and again per voiced
	// line. Cheap queries, but they are also five chances for the router, the referee and the
	// rail to be looking at casts read at different instants, which is the disagreement this
	// whole struct exists to prevent.
	Cast []store.Character
	// Rail is who is present at RailLimit width: what the router may route into, what the
	// referee may aim at, and what the rail shows. Present above is the same scan at
	// MaxPressures, which is a prompt budget for what four people WANT; this one decides what
	// may be acted upon at all and must never be narrower than the faces the player can click.
	//
	// Carried because the turn loop and resolveCheck computed it separately and identically,
	// off two separate reads of the cast.
	Rail []store.Character
	// Plan is what this scene is FOR, the zero value when it has none — which is every
	// campaign written before plans existed, and every close where the model was unreachable.
	//
	// Carried rather than read in direct() because the beat needs it twice over: the Director
	// is offered its open steps, and finishBeat then stamps whichever one the answer named onto
	// the turn and closes it. Two reads would be two chances for a step to be advanced against
	// a plan that had been revised in between.
	Plan store.ScenePlan
	// Turns is this scene's recent transcript as rows, the same read the history and the
	// present list are built from.
	//
	// Carried rather than re-read because voiceSlots asks a question about ROLES — who answered
	// last — and agents.Exchange has flattened them into narrator-or-player by then. Reading
	// the scene a second time inside the turn would also let the player's own line, appended
	// moments earlier, change the answer.
	Turns []store.Turn
}

// buildInput assembles everything the Narrator sees for one turn.
func (s *SessionService) buildInput(ctx context.Context, campaignID, input string) (turnContext, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return turnContext{}, codedStorageErr(err)
	}
	pc, err := s.st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return turnContext{}, codedStorageErr(err)
	}
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return turnContext{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	// Effective: what is written on them plus what their gear grants. An item's mechanical
	// arm is derived at read time and never stored, so this is the only place it exists.
	tags, err := s.st.EffectiveTags(ctx, campaignID, pc.ID)
	if err != nil {
		return turnContext{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	card, goal := s.playerCard(ctx, pc)
	// Scoped to the scene for the same reason the transcript is: a closed scene has been
	// replaced by its summary, and feeding its turns back verbatim would have the Narrator
	// answering a situation the player has already left.
	history, err := s.st.SceneTurns(ctx, campaignID, scene.ID, HistoryTurns)
	if err != nil {
		return turnContext{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// Canon is rebuilt each turn so edits in the World tab take effect immediately.
	worldRules, err := s.st.WorldRules(ctx, campaignID)
	if err != nil {
		return turnContext{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	factions, err := s.st.Factions(ctx, campaignID)
	if err != nil {
		return turnContext{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	block, err := canon.Build(entriesFor(worldRules, factions), CanonBudget, canon.Estimate)
	if err != nil {
		return turnContext{}, apperr.Wrap(apperr.CodeInternal, err)
	}

	// What happened before the verbatim window, layered arcs → chapters → scenes so nothing is
	// told twice. Without it a long campaign forgets everything older than HistoryTurns; with
	// only the scene level, which is all there was before the pyramid, it forgot everything
	// older than six scenes however long it ran.
	var story []string
	for _, sum := range s.storySoFar(ctx, campaignID) {
		story = append(story, "- "+sum.Text)
	}

	exchanges := make([]agents.Exchange, 0, len(history))
	for _, t := range history {
		exchanges = append(exchanges, agents.Exchange{Role: t.Role, Speaker: t.Speaker, Content: t.Content})
	}

	// One read of the player's corrections for the whole turn. presentIn would read them
	// again on its own; passing the set it already has keeps the router, the referee and the
	// pressure block looking at the same room.
	absent, _ := s.st.AbsentIn(ctx, scene.ID)
	cast := npcsOf(ctx, s.st, campaignID)
	// Scanned ONCE at the wider limit, and the narrower list is its prefix. presentAmong walks
	// the transcript newest-first and stops when it has `limit` people, so the first
	// MaxPressures of a RailLimit scan are exactly what a MaxPressures scan would have
	// returned — the same people in the same order. Two scans could only ever differ by being
	// run against different inputs, which is the failure this struct exists to prevent.
	rail := presentAmong(cast, history, absent, RailLimit)
	present := rail
	if len(present) > MaxPressures {
		present = present[:MaxPressures]
	}

	// Where this is happening. Best-effort, like every other enrichment on this path: a
	// storage hiccup costs the Narrator its sense of place for one turn and must not cost the
	// turn. A scene set nowhere renders as nothing at all, which is how every campaign before
	// migration 012 reads and how one that never names a place goes on reading.
	// Best-effort, like the place below it: a scene whose plan cannot be read is a scene with
	// no plan, which is a state the whole feature is built to degrade into.
	plan, _, _ := s.st.Plan(ctx, scene.ID)

	place, _, _ := s.st.ScenePlace(ctx, campaignID, scene.ID)
	placeBlock := ""
	if place.ID != "" {
		conditions, _ := s.st.ActiveTags(ctx, campaignID, place.ID)
		placeBlock = agents.PlaceBlock(place.Name, place.Description, conditions)
	}

	return turnContext{
		In: agents.NarratorInput{
			NarrativeLang: c.NarrativeLang,
			Register:      c.Register,
			Canon:         block.Text,
			Brief:         c.Brief,
			StorySoFar:    strings.Join(story, "\n"),
			CharacterName: pc.Name,
			Persona:       pc.Persona,
			CardBlock:     card,
			LongTermGoal:  goal,
			Tags:          tags,
			Pressures:     s.pressures(ctx, campaignID, pc.Name, present),
			Place:         placeBlock,
			Gear:          s.gearBlock(ctx, campaignID, pc),
			Objectives:    s.objectives(ctx, campaignID, pc),
			History:       exchanges,
			PlayerInput:   input,
		},
		Scene: scene, Campaign: c, PC: pc, Present: present, Absent: absent,
		Place: place, Plan: plan, Turns: history, Cast: cast, Rail: rail,
	}, nil
}

// MaxPressures caps how many characters' wants reach the Narrator.
//
// Four, because the block sits between the player's card and the format directive, and a
// campaign with thirty NPCs would otherwise push the directives a small model weights most
// off the end of the prompt. Four is also about as many people as a scene has in it.
const MaxPressures = 4

// pressures renders what the other people in this scene want.
func (s *SessionService) pressures(
	ctx context.Context, campaignID, playerName string, present []store.Character,
) string {
	// One read for everyone in the room. Bounded at MaxPressures (4) so this was never the
	// expensive N+1 castOf was, but the two build the same thing from the same rows and a
	// second query shape here is how the rail and the prompt start disagreeing.
	states, err := s.st.AllNPCStates(ctx, campaignID)
	if err != nil {
		return ""
	}
	ps := make([]memory.Pressure, 0, len(present))
	for _, npc := range present {
		state := store.StateOf(states, npc.ID)
		p := memory.Pressure{
			Name:        npc.Name,
			Wants:       state.ShortTermGoal,
			Blocked:     state.GoalStatus == store.GoalBlocked,
			NextStep:    state.NextStep,
			Disposition: state.Disposition,
			Closeness:   state.Closeness,
		}
		// A character whose short-term goal is done, abandoned or never written still wants
		// what they have always wanted. Falling back to it keeps them a person with an aim
		// rather than a name with a feeling.
		if p.Wants == "" || state.GoalStatus == store.GoalAchieved || state.GoalStatus == store.GoalAbandoned {
			p.Wants, p.Blocked, p.NextStep = state.LongTermGoal, false, ""
		}
		ps = append(ps, p)
	}
	return memory.Pressures(ps, playerName)
}

// objectives renders what the player is working on, for the two agents that write prose.
//
// Open ones only: a finished quest is not a want and an abandoned one is the opposite of one,
// and both would be prompt spent on something the player has stopped caring about.
//
// Best-effort, like every other enrichment on this path: a storage hiccup costs the Narrator
// a section and must never cost the turn.
//
// The SKILL CHECK does not get this, and that is the load-bearing half. A referee that knows
// the player needs this roll to succeed will decide that it does — it is already choosing the
// consequences, and handing it the stakes turns a check into a formality.
func (s *SessionService) objectives(ctx context.Context, campaignID string, pc store.Character) string {
	open, err := s.st.OpenObjectives(ctx, campaignID, pc.ID)
	if err != nil || len(open) == 0 {
		return ""
	}
	out := make([]agents.Objective, 0, len(open))
	for _, o := range open {
		out = append(out, agents.Objective{
			Title: o.Title, Progress: o.Progress, NextStep: o.NextStep,
			Blocked: o.Status == store.GoalBlocked,
		})
	}
	return agents.ObjectiveBlock(pc.Name, out)
}

// playerCard renders the player character's card for a narrating agent, and returns their
// long-term goal alongside it.
//
// Best-effort on purpose: a card that fails to load costs description, and description must
// never be enough to stop a turn. The renderer already withholds secrets, voice and speech
// from this path — see memory.narratorCardOrder.
//
// The goal lives in npc_state, keyed by the player's own id. One home for "what this character
// is ultimately after", whichever kind of character it is; play never writes the player's,
// because the chronicler skips them and the world tick only ever targets NPCs.
func (s *SessionService) playerCard(ctx context.Context, pc store.Character) (string, string) {
	card, err := s.st.Card(ctx, pc.ID)
	if err != nil {
		return "", ""
	}
	block, err := memory.CardBlock(memoryCard(card), memory.CardBudget, nil)
	if err != nil {
		return "", ""
	}
	goal := ""
	if state, err := s.st.NPCState(ctx, pc.ID); err == nil {
		goal = state.LongTermGoal
	}
	return block.Text, goal
}

// gearBlock renders what the player has on them for a prose agent.
//
// A separate read from the referee's, on every narrated turn rather than only on a check —
// which is the point: the aftermath covers the beat a thing broke in, and this covers every
// beat after it, most of which have no roll in them at all. Two queries against ~5s of
// generation.
func (s *SessionService) gearBlock(ctx context.Context, campaignID string, pc store.Character) string {
	items, states := s.carriedBy(ctx, campaignID, pc.ID, agents.MaxGearShown)
	carried := make([]agents.CarriedItem, 0, len(items))
	for _, it := range items {
		carried = append(carried, agents.CarriedItem{Name: it.Name, States: states[it.ID]})
	}
	return agents.GearBlock(pc.Name, carried)
}

// wornBlock renders what an NPC is wearing and carrying, for their own prompt.
//
// The player's gearBlock is the same two reads against a different owner, and the two are kept
// apart only by which framing they end in — see agents.WornBlock, which asks for the thing
// agents.GearBlock forbids.
//
// Most calls find nothing. A walk-on is created with no item rows and stays that way unless
// somebody edits it, so this is two cheap queries that usually return empty against a ~4s
// generation, and it costs a turn nothing when the cast has no gear authored.
func (s *SessionService) wornBlock(ctx context.Context, campaignID string, npc store.Character) string {
	items, states := s.carriedBy(ctx, campaignID, npc.ID, agents.MaxGearShown)
	carried := make([]agents.CarriedItem, 0, len(items))
	for _, it := range items {
		carried = append(carried, agents.CarriedItem{Name: it.Name, States: states[it.ID]})
	}
	return agents.WornBlock(npc.Name, carried)
}

// carriedBy picks the things worth telling an agent about, with their states.
//
// Equipped first, then the rest, capped by the caller — what is in somebody's hands is both
// what a roll is most likely to ruin and what a beat is most likely to reach for. Money is
// excluded outright: a purse cannot be blunt, it grants nothing for a state to suppress, and
// naming it spends one of very few slots on the one kind of thing with no surface at all.
//
// Best-effort. A failed read costs the referee the chance to break something and the Narrator
// the chance to mention it, neither of which is worth failing a player's turn over.
func (s *SessionService) carriedBy(
	ctx context.Context, campaignID, ownerID string, limit int,
) ([]store.Item, map[string][]rules.Tag) {
	items, err := s.st.Items(ctx, campaignID, ownerID)
	if err != nil {
		return nil, nil
	}
	ordered := make([]store.Item, 0, len(items))
	for _, it := range items {
		if it.Kind != store.ItemMoney && it.Equipped {
			ordered = append(ordered, it)
		}
	}
	for _, it := range items {
		if it.Kind != store.ItemMoney && !it.Equipped {
			ordered = append(ordered, it)
		}
	}
	if len(ordered) > limit {
		ordered = ordered[:limit]
	}
	states, err := s.st.ItemStatesFor(ctx, campaignID, ordered)
	if err != nil {
		states = map[string][]rules.Tag{}
	}
	return ordered, states
}

// npcInput assembles what one NPC needs to speak: their digest, the world, and the exchange
// so far.
//
// The digest is built fresh each time rather than cached, so an NPC reflects everything that
// has happened up to this instant — including a tag applied earlier in the same scene.
func (s *SessionService) npcInput(
	ctx context.Context, campaignID string, c store.Campaign, pc, npc store.Character,
	narratorIn agents.NarratorInput, input string,
) (agents.NPCInput, error) {
	state, err := s.st.NPCState(ctx, npc.ID)
	if err != nil {
		return agents.NPCInput{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	tags, err := s.st.EffectiveTags(ctx, campaignID, npc.ID)
	if err != nil {
		return agents.NPCInput{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	factions, err := s.st.FactionsOf(ctx, campaignID, npc.ID)
	if err != nil {
		return agents.NPCInput{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// Membership is the leverage: a faction's code and the player's standing with it reach
	// the member here, so authoring the faction once shapes everyone in it.
	mf := make([]memory.Faction, 0, len(factions))
	for _, f := range factions {
		tenets := make([]string, 0, len(f.Tenets))
		for _, t := range f.Tenets {
			tenets = append(tenets, t.Text)
		}
		// The rank is read per membership, so an NPC's digest can say "You are captain of the
		// Warriors of Winda" rather than the weaker "You belong to".
		memberRank, _ := s.st.RankIn(ctx, npc.ID, f.ID)
		mf = append(mf, memory.Faction{
			Name: f.Name, Tenets: tenets,
			Standing: f.Standing, StandingReason: f.StandingReason,
			Rank: memberRank,
		})
	}

	// What this NPC personally remembers, plus what they witnessed that bears on what the
	// player just said. Retrieval is witness-scoped, so an NPC who was not there gets
	// nothing back and cannot answer for it.
	episodes, _ := s.st.EpisodesFor(ctx, campaignID, npc.ID, 5)
	facts, _ := s.st.FactsKnownBy(ctx, campaignID, npc.ID, input, 5)

	me := make([]memory.Episode, 0, len(episodes))
	for _, e := range episodes {
		me = append(me, memory.Episode{Text: e.Text, Salience: e.Salience, Turn: e.CreatedTurn})
	}
	mfacts := make([]memory.Fact, 0, len(facts))
	for _, f := range facts {
		mfacts = append(mfacts, memory.Fact{Text: f.Text, Salience: f.Salience, Turn: f.CreatedTurn})
	}

	// Best-effort, like the player's: an NPC without their card is a thinner NPC, not a
	// failed turn.
	npcCard, _ := s.st.Card(ctx, npc.ID)

	digest, err := memory.Build(memory.DigestInput{
		Name:              npc.Name,
		PlayerName:        pc.Name,
		Persona:           npc.Persona,
		Voice:             npc.Voice,
		Card:              memoryCard(npcCard),
		LongTermGoal:      state.LongTermGoal,
		ShortTermGoal:     state.ShortTermGoal,
		GoalStatus:        state.GoalStatus,
		NextStep:          state.NextStep,
		Disposition:       state.Disposition,
		DispositionReason: state.DispositionReason,
		Closeness:         state.Closeness,
		Tags:              tags,
		Factions:          mf,
		Episodes:          me,
		Facts:             mfacts,
		CurrentTurn:       c.TurnCounter,
	}, memory.DefaultBudget, nil)
	if err != nil {
		return agents.NPCInput{}, apperr.Wrap(apperr.CodeInternal, err)
	}

	return agents.NPCInput{
		NarrativeLang: c.NarrativeLang,
		Register:      c.Register,
		Canon:         narratorIn.Canon,
		Digest:        digest.Text,
		Name:          npc.Name,
		PlayerName:    pc.Name,
		Gear:          s.wornBlock(ctx, campaignID, npc),
		History:       narratorIn.History,
		PlayerInput:   input,
	}, nil
}
