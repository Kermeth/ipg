package app

import (
	"context"
	"sort"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// the skill check: what the referee is asked, what the dice decide, and what
// lands because of it.
//
// Split out of sessionservice.go, which had grown to 3547 lines. Nothing moved but the
// declarations themselves; SessionService is one type across these files and worldtick.go
// and rollup.go, exactly as CanonService and PlaceService are each spread over two.

// feelingsToward reports what the target thinks of the player and what their faction does.
//
// Both were declared on rules.Request from the first milestone and neither was ever set by the
// one caller that builds one, so a stranger, a friend and someone who hates you all rolled
// identically — and the readout, which exists to explain a roll, had nothing to explain.
//
// Best-effort: a missing row is a zero, which is the correct answer for someone nobody has
// feelings about.
// feelings is what one character carries into a roll aimed at them. A struct rather than three
// bare ints returned in a row: they are all int and all about the same person, so a transposed
// pair would compile and quietly move the wrong number.
type feelings struct {
	Standing    int
	Disposition int
	Closeness   int
}

func (s *SessionService) feelingsToward(
	ctx context.Context, campaignID, targetID string,
) feelings {
	if targetID == "" {
		return feelings{}
	}
	var f feelings
	if state, err := s.st.NPCState(ctx, targetID); err == nil {
		f.Disposition, f.Closeness = state.Disposition, state.Closeness
	}
	if factions, err := s.st.FactionsOf(ctx, campaignID, targetID); err == nil && len(factions) > 0 {
		// One membership's worth. Summing them would let a well-connected NPC carry three
		// standings into a single roll, which no other input to the dice can do.
		f.Standing, _ = s.st.StandingWith(ctx, campaignID, factions[0].ID)
	}
	return f
}

// checkResult is a resolved check: what to show the player, and what band it landed in.
//
// The band is separate from the readout rather than parsed back out of it. The Director's
// allowed moves are chosen from the band, and recovering a mechanical fact by reading a string
// built for human eyes is how that string becomes a format nobody can change.
type checkResult struct {
	Readout string
	// Aftermath is what the roll changed, rendered for the Narrator and stored on the turn.
	//
	// Separate from Readout because the two answer different questions and neither implies the
	// other: the readout is the arithmetic, this is the cost. The Narrator had only the first,
	// which is how a missed ambush produced a beat with no wound in it.
	Aftermath string
	Band      rules.Band
	// Detail is the same roll as a structure, for the screen. Never nil on a successful
	// check: a roll the player cannot take apart is a tag system they cannot see working.
	Detail *rules.Detail
}

// attempt is who is trying something, and what the referee should read about it.
//
// It exists because "the actor" stopped being a synonym for "the player". On a player's turn it
// is the player and their own line, and `Pin` is false — the referee may still name somebody
// else, which is how asking a healer to close a wound becomes the healer's roll. On the world's
// turn Go has already decided who is acting from a scene-plan step, and `Pin` takes that one
// question away from the referee while leaving it every other: the kind, which tags apply, and
// a pre-committed consequence for all three bands.
type attempt struct {
	// Actor is whoever is attempting it. The player, on nearly every turn.
	Actor store.Character
	// Text is what the referee reads in place of a player's line.
	Text string
	// Pin says the actor was Go's decision. It narrows the grammar's actor arm to one handle,
	// so a referee asked to price a guard's attempt cannot quietly reassign it to the player.
	Pin bool
}

// checkInputs is everything the referee is shown and everything the dice will use, read from
// the database rather than decided by anybody.
//
// It exists because a check now happens in TWO halves with a player's decision between them —
// once to ask the question, once to answer it — and the one thing that must never happen is
// for the halves to gather this differently. The modifiers on screen would then be a promise
// the dice do not keep, silently, in the one place the player is being asked to trust the
// arithmetic. So it is gathered by ONE function called twice, and nothing may change the
// world in between: every mutating path refuses while a check is pending.
type checkInputs struct {
	ActorTags       []rules.Tag
	ByOwner         map[string][]rules.Tag
	Scene           []agents.SceneEntity
	PlaceConditions []rules.Tag
	PlaceSlugs      []string
	PlaceVocabulary []string
	Carried         []store.Item
	Handles         []agents.ItemHandle
	ItemVocabulary  []string
	Removable       []string
}

// gatherCheck reads everything a check depends on. No model call, no writes.
func (s *SessionService) gatherCheck(
	ctx context.Context, campaignID string, c store.Campaign, pc store.Character,
	place store.Place, present []store.Character, att attempt,
) (checkInputs, error) {
	var in checkInputs

	actorTags, err := s.st.EffectiveTags(ctx, campaignID, att.Actor.ID)
	if err != nil {
		return in, apperr.Wrap(apperr.CodeStorage, err)
	}
	in.ActorTags = actorTags
	// Everything in the campaign that is not the player character is a potential target, and
	// everyone's gear counts: an armoured bandit is harder to hit whether the armour is a tag
	// somebody wrote or a coat they are wearing.
	byOwner, err := s.st.AllEffectiveTags(ctx, campaignID)
	if err != nil {
		return in, apperr.Wrap(apperr.CodeStorage, err)
	}
	// Whoever is ATTEMPTING it is removed rather than the player specifically. Nobody is their
	// own target — the consequences owned by `actor` already cover somebody acting on
	// themselves, and a participant on both sides would have their tags counted once forward
	// and once inverted.
	delete(byOwner, att.Actor.ID)
	in.ByOwner = byOwner

	// Who is in THIS scene, not who the campaign has ever held. The prompt's heading has said
	// "Others present" since M0 and the list under it was the whole cast, so a guard the
	// player robbed three scenes ago was offered as a target every turn — and a line merely
	// RECOUNTING that robbery could be answered by rolling against him. An entity list is a
	// list of things that can be swung at, and somebody two districts away is not one.
	//
	// The cast, not the tag owners. Building this list from tags meant an NPC who had none yet
	// never appeared as a possible target — and an op owned by "target" is rejected when there
	// is no target, so a bandit could never take their FIRST wound.
	//
	// RailLimit rather than MaxPressures: the pressure block is a prompt budget for what four
	// people want, but this list decides what may be acted upon at all, and it must not be
	// narrower than the cast the rail is showing the player next to the text box.
	in.Scene = make([]agents.SceneEntity, 0, len(present)+1)
	// The PLAYER is an ordinary entity here whenever somebody else is holding the dice. Left
	// out, an NPC acting on the player would have nobody to act on — the referee would answer a
	// target of `actor`, which now means the attempter, and resolve to the person acting on
	// themselves. They are offered FIRST because the world's dice are nearly always aimed at
	// them and a model reaches for what it read first.
	if att.Actor.ID != pc.ID {
		in.Scene = append(in.Scene, agents.SceneEntity{
			ID: pc.ID, Name: pc.Name, Tags: playerTagsFor(ctx, s, campaignID, pc),
		})
	}
	for _, npc := range present {
		if npc.ID == att.Actor.ID {
			continue // they are the one attempting; see the delete above
		}
		in.Scene = append(in.Scene, agents.SceneEntity{ID: npc.ID, Name: npc.Name, Tags: byOwner[npc.ID]})
	}

	// The room, as slugs and nothing else. It is deliberately NOT in Scene: an entity list is
	// a list of things that can be swung at, and a referee offered "the Copper Kettle" as one
	// will target the building.
	in.PlaceSlugs = []string{}
	placeConditions, err := s.st.ActiveTags(ctx, campaignID, place.ID)
	if err != nil {
		return in, apperr.Wrap(apperr.CodeStorage, err)
	}
	in.PlaceConditions = placeConditions
	for _, t := range placeConditions {
		in.PlaceSlugs = append(in.PlaceSlugs, t.Slug)
	}

	// What a roll may make true of the room, offered only when there is a room. A scene set
	// nowhere named has no row for a condition to attach to, so Resolve would reject the op —
	// and a prompt that invites an answer the engine then throws away is a prompt teaching the
	// model to waste tokens.
	in.PlaceVocabulary = []string{}
	if place.ID != "" {
		in.PlaceVocabulary = rules.PlaceConditionSlugs()
	}

	// What a roll may ruin. The player's things only, and the vocabulary comes with them — an
	// empty list removes both the handles from the grammar and the paragraph offering them, so
	// a character carrying nothing gets exactly the prompt this agent had before items existed.
	in.Carried, in.Handles = s.itemHandles(ctx, campaignID, pc.ID)
	in.ItemVocabulary = []string{}
	if len(in.Handles) > 0 {
		in.ItemVocabulary = rules.ItemStateSlugs()
	}

	// What a roll may take AWAY, which is a narrower thing than what is true.
	//
	// A remove UPDATEs the tags table (store.ApplyEffects), and a GRANTED tag has no row there
	// — an item's mechanical arm is composed at read time and never written. So a removal aimed
	// at one matches zero rows, never reaches landed, and the aftermath block stays honest and
	// says nothing: a silent no-op on a turn whose prose is then free to describe a coat being
	// ruined that the sheet still calls clean.
	//
	// The fix is this codebase's own discipline three times over — AllowedMoves, StayHandle,
	// the item handles above — remove the cheap wrong alternative rather than argue with it in
	// words. Only these slugs may be named by a removal, so one that could never land is
	// UNEMITTABLE rather than merely discarded.
	// The owners a removal may reach include BOTH the attempter and the player: on the world's
	// turn those are two different people, and a guard's attempt that lifts the player's
	// `braced` has to be able to name it.
	in.Removable = s.removableSlugs(ctx, campaignID, att.Actor.ID, pc.ID, place.ID, present, in.Carried)
	return in, nil
}

// playerTagsFor reads the player's effective tags for the one case that needs them separately:
// somebody else is attempting, so the player is an entity in the scene rather than the actor.
//
// Best-effort — a failed read costs the referee its knowledge of what the player is carrying
// into the blow, and must not cost the beat.
func playerTagsFor(ctx context.Context, s *SessionService, campaignID string, pc store.Character) []rules.Tag {
	tags, err := s.st.EffectiveTags(ctx, campaignID, pc.ID)
	if err != nil {
		return nil
	}
	return tags
}

// planCheck is the first half of a check: ask the referee what this is and what it costs.
//
// One model call, ~6s, and everything it decides is decided BEFORE the dice — which action
// kind, which tags apply on each side, who is attempting it, and a pre-committed consequence
// for every one of the three bands. That ordering is the oldest decision in this engine and
// it is the whole reason a check can be paused at all: there is nothing left for the model to
// soften once the roll is known, so the player can be shown the stakes and asked.
//
// It WRITES, once: a target the cast has never held becomes a walk-on here, so the plan that
// gets persisted names a row that exists. Doing it later would leave the stored plan pointing
// at a bare name and the second half inventing a character to make the blow land.
func (s *SessionService) planCheck(
	ctx context.Context, campaignID string, c store.Campaign, pc store.Character,
	place store.Place, cast, present []store.Character, att attempt,
) (agents.CheckPlan, error) {
	client := s.settings.koboldClient()
	if client == nil {
		return agents.CheckPlan{}, apperr.New(apperr.CodeNoModel, "no model")
	}
	in, err := s.gatherCheck(ctx, campaignID, c, pc, place, present, att)
	if err != nil {
		return agents.CheckPlan{}, err
	}

	plan, err := agents.NewSkillCheck(client).Plan(ctx, agents.SkillCheckInput{
		NarrativeLang: c.NarrativeLang,
		// Whoever is attempting it, under the handle `actor` — which is the same word
		// rules.OwnerActor uses, and that is the point: one meaning for one word, so a
		// consequence the referee writes against `actor` lands on the person it named.
		ActorName:       att.Actor.Name,
		ActorID:         att.Actor.ID,
		ActorTags:       in.ActorTags,
		Pinned:          att.Pin,
		Scene:           in.Scene,
		Vocabulary:      s.vocabulary(ctx, campaignID, c.Register),
		PlaceConditions: in.PlaceSlugs,
		PlaceVocabulary: in.PlaceVocabulary,
		Items:           in.Handles,
		ItemVocabulary:  in.ItemVocabulary,
		Removable:       in.Removable,
		PlayerInput:     att.Text,
	})
	if err != nil {
		return agents.CheckPlan{}, err
	}

	// The referee named someone the cast has never held — a character the Narrator introduced
	// in prose. Bring them into being now, so the blow has somewhere to land. They are marked
	// ephemeral and forgotten at scene end unless the story keeps them.
	//
	// Unless the cast DOES hold them and this scene does not. walkOn deduplicates by name, so
	// without this the narrowed list buys nothing: the referee answers "the guard", no handle
	// matches, ProposedName says it is a usable name, and walkOn hands back the very row that
	// was left out of the prompt on purpose. An absent target resolves to none, which is what
	// an action on nobody in particular has always resolved to — the roll still happens, and
	// the consequences owned by "target" are dropped by resolveOps.
	if plan.Target == "" && plan.NewTarget != "" && !offstage(cast, present, plan.NewTarget) {
		if walkOn, err := s.walkOn(ctx, campaignID, plan.NewTarget); err == nil {
			plan.Target = walkOn.ID
		}
	}
	return plan, nil
}

// checkParts is who and what a built request turned out to be about, kept beside the request
// so the half that applies it does not have to work the same things out again.
type checkParts struct {
	Request   rules.Request
	ActorID   string
	ActorName string
	Carried   []store.Item
	Toward    feelings
}

// checkRequest builds the roll from a plan the referee already made.
//
// Called by BOTH halves of a check — once to preview it, once to resolve it — which is the
// guarantee that the arithmetic a player was shown is the arithmetic that runs. No model call
// and no writes: everything here is the plan plus rows.
//
// atTurn is passed rather than read off the campaign, and that is the load-bearing parameter.
// Rolls come from (seed, turn), so the turn index has to be the one the question was asked at:
// the live counter moves whenever a turn is appended, and Travel appends one.
func (s *SessionService) checkRequest(
	ctx context.Context, campaignID string, c store.Campaign, pc store.Character,
	place store.Place, cast, present []store.Character, plan agents.CheckPlan,
	att attempt, atTurn int,
) (checkParts, error) {
	var parts checkParts
	in, err := s.gatherCheck(ctx, campaignID, c, pc, place, present, att)
	if err != nil {
		return parts, err
	}
	parts.Carried = in.Carried

	// Whoever is attempting this, which gatherCheck has already read the tags of.
	actorID, actorName := att.Actor.ID, att.Actor.Name
	actorTags := in.ActorTags

	// The referee may REASSIGN it, and only when Go has not pinned anybody. That is the mend
	// case: the player asks a healer to close a wound, the referee names her, and the roll
	// becomes hers with her tags — it can fail like any other. When the world is acting on its
	// own initiative the actor is not the referee's to choose, and the grammar has already made
	// any other answer unemittable; this is the half that holds when KoboldCpp silently
	// discards a grammar.
	if !att.Pin {
		if npc, ok := findByID(cast, plan.Actor); ok && plan.Actor != att.Actor.ID {
			actorID, actorName = npc.ID, npc.Name
			// Their tags, not the player's — otherwise the healer rolls with the patient's
			// wounds counting against them, which is the wrong sign on the wrong person.
			actorTags = in.ByOwner[npc.ID]
		}
	}
	parts.ActorID, parts.ActorName = actorID, actorName

	// The attempter's tags come from ActorTags and everybody else's from ByOwner, because
	// gatherCheck deleted the attempter from the second. Keyed on the ATTEMPTER rather than on
	// the player: those are the same person on nearly every turn and are not always, and the
	// day they differ this decides whose wounds count against the roll.
	tagsOf := func(id string) []rules.Tag {
		if id == att.Actor.ID {
			return in.ActorTags
		}
		return in.ByOwner[id]
	}

	target := &rules.Participant{ID: plan.Target, Tags: tagsOf(plan.Target)}
	if plan.Target == "" {
		target = nil // an action on nobody in particular, like forcing a door
	}

	riders, err := s.st.ActiveRiders(ctx, campaignID)
	if err != nil {
		return parts, apperr.Wrap(apperr.CodeStorage, err)
	}
	// The room's conditions ride along as world rules rather than as tags on either
	// participant. On the actor they would be optional — the referee has to notice and name
	// them — and on both sides they cancel exactly, because a target's tags invert. Appended
	// after the authored riders so a place can never displace one.
	//
	// Which of them fire depends on plan.Kind, which the referee has just decided: a fire
	// hinders running and leaves the talking alone. See rules.PlaceRiders.
	riders = append(riders, rules.PlaceRiders(in.PlaceConditions)...)

	// How the target feels about the person acting on them. Skipped when the target IS the
	// player: the app models NPCs' feelings toward the player and not the reverse, so reading a
	// disposition row here would find none — and reading the player's standing with their own
	// faction would apply a modifier that means nothing.
	if plan.Target != pc.ID {
		parts.Toward = s.feelingsToward(ctx, campaignID, plan.Target)
	} else if actorID != pc.ID {
		// Somebody is acting ON the player, which is new, and only ONE of the three feelings
		// carries over. Closeness is a property of the PAIR — npc_state.closeness is how far
		// past strangers those two are — so it is as true of her reaching for him as of him
		// reaching for her, and it is read off the actor's own row.
		//
		// Disposition and standing are deliberately left at zero. Request.Disposition means
		// "how the TARGET feels about the actor", and what the schema holds is how the NPC
		// feels about the PLAYER — the other direction, which is not modelled anywhere. Putting
		// the actor's own disposition in that field would read as: a guard who loathes the
		// player is WORSE at hitting them, because Band3(-3) is -1 on the attacker's roll. That
		// is not a smaller version of the right answer, it is the wrong sign, and a modifier
		// with the wrong sign is worse than a missing one.
		parts.Toward.Closeness = s.feelingsToward(ctx, campaignID, actorID).Closeness
	}
	// How close the two of them have become, as one more rider. A rider rather than a field on
	// Request for the reason the room is one: Predicate already does the kind-scoping, so
	// "this counts on an advance and a persuasion and nowhere else" is stated once, in
	// rules.BondRiders, in the vocabulary an authored rule would use. Worth at most +1, and it
	// contributes nothing at all below closeness 2, so the common roll is unchanged.
	riders = append(riders, rules.BondRiders(parts.Toward.Closeness)...)

	parts.Request = rules.Request{
		Kind: plan.Kind, Seed: c.Seed, Turn: atTurn,
		Actor:       rules.Participant{ID: actorID, Tags: actorTags},
		Target:      target,
		ActorSlugs:  plan.ActorTags,
		TargetSlugs: plan.TargetTags,
		Standing:    parts.Toward.Standing,
		Disposition: parts.Toward.Disposition,
		// What an owner of "scene" resolves to. Empty is the honest answer for a scene set
		// nowhere named, and resolveOps rejects the op rather than inventing an owner.
		PlaceID:      place.ID,
		Rules:        riders,
		Consequences: plan.Consequences(),
	}
	return parts, nil
}

// applyCheck is the second half: roll the dice and write down what they made true.
//
// Pure Go from here down — no model is consulted after the player has seen the odds, which is
// the point of the whole arrangement. Everything this applies was already decided: the branch
// it takes is the one the referee pre-committed for whichever band came up.
func (s *SessionService) applyCheck(
	ctx context.Context, campaignID string, c store.Campaign, pc store.Character,
	place store.Place, cast []store.Character, plan agents.CheckPlan, parts checkParts,
) (checkResult, error) {
	res := rules.Resolve(parts.Request)

	// LANDED, not proposed. A referee that answers wounded for somebody already wounded
	// proposes a change the store correctly ignores, and telling the Narrator about it would
	// have it write a fresh injury for a state that never moved.
	landed, err := s.st.ApplyEffects(ctx, campaignID, res.Effects, c.TurnCounter)
	if err != nil {
		return checkResult{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	// One check is one exchange. Clearing them here, after the effects land, is what makes an
	// exchange tag last exactly one: the ones just created survive, and whatever was earned
	// last turn has now been spent.
	if _, err := s.st.ExpireExchange(ctx, campaignID, c.TurnCounter); err != nil {
		return checkResult{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// The roll moved how the target feels, and this is where that lands.
	//
	// Guarded on the PLAYER being the one who acted, because the schema holds one feeling per
	// NPC and it is their feeling about the player: an NPC healing another NPC has nobody whose
	// row this could be. The reason is left alone deliberately — it is prose, it is rendered
	// into the target's own digest by memory.dispositionLine, and it would have to be written
	// in the campaign's narrative language, which is not something Go writes anywhere in this
	// app.
	//
	// Best-effort: a feeling that fails to move must not cost the player the roll it came from.
	//
	// Closeness rides along, because Resolve reports both under its own target guard and this
	// service only decides whether the row is one it may write. The engine owns WHEN a feeling
	// moves; internal/app owns WHERE it lands.
	if parts.ActorID == pc.ID && plan.Target != "" && plan.Target != pc.ID {
		_ = s.st.AdjustFeelings(ctx, plan.Target, res.DispositionShift, res.ClosenessShift, "")
	}
	// The target as a NAME. The referee answers with a handle, resolveTarget turns that into a
	// store id, and neither is a thing to show a player — least of all a walk-on's id, which
	// may not name anybody by the time the scene ends.
	targetName := ""
	switch {
	case plan.Target == "":
	case plan.Target == pc.ID:
		targetName = pc.Name
	default:
		if named, ok := findByID(cast, plan.Target); ok {
			targetName = named.Name
		}
	}

	// The actor's name only when it was not the player, matching Detail.Actor's contract.
	rolledBy := ""
	if parts.ActorID != pc.ID {
		rolledBy = parts.ActorName
	}
	detail := rules.Describe(plan.Kind, rolledBy, targetName, res)
	return checkResult{
		Readout:   rules.Readout(res),
		Aftermath: agents.AftermathBlock(consequencesOf(landed, pc, cast, place, parts.Carried, c.NarrativeLang)),
		Band:      res.Outcome.Band,
		Detail:    &detail,
	}, nil
}

// itemHandles picks the things a roll may ruin, and returns them beside the rows they came
// from so the aftermath can name what changed.
//
// Equipped first, then the rest, capped at agents.MaxItemHandles. What is in somebody's hands
// is what an attempt is most likely to damage, and the cap is a prompt budget on the shortest
// prompt in the app rather than a statement about how much anyone may carry.
//
// Money is excluded outright. A purse cannot be `blunt`, it grants nothing for a state to
// suppress, and offering it is one of four slots spent on the one kind of thing that has no
// mechanical surface at all.
//
// Best-effort: a failed read costs the referee the chance to break something this turn, which
// is not worth failing a player's turn over.
// removableSlugs is every slug a `remove` op could actually clear this turn.
//
// WRITTEN tags only, and that is the whole point — see the call site. A granted tag has no row
// in `tags`, so removing one affects nothing; offering it is offering an op that cannot work.
//
// Scoped to the owners the referee may aim at rather than to the campaign, because the union is
// enumerated into the grammar and a campaign's whole history of conditions would be a long rule
// full of slugs belonging to people who are not in the room. Deduplicated and sorted, so the
// grammar is stable between turns with the same state — an unstable prompt prefix is one
// KoboldCpp cannot fast-forward.
//
// Best-effort: a failed read costs the referee the ability to take anything away this turn, and
// the empty case is already handled — buildSkillCheckGrammar drops the `remove` arm entirely,
// which is correct, since with nothing written there is nothing any removal could have reached.
func (s *SessionService) removableSlugs(
	ctx context.Context, campaignID, actorID, playerID, placeID string,
	present []store.Character, carried []store.Item,
) []string {
	all, err := s.st.AllActiveTags(ctx, campaignID)
	if err != nil {
		return nil
	}
	owners := map[string]bool{actorID: true, playerID: true}
	if placeID != "" {
		owners[placeID] = true
	}
	for _, npc := range present {
		owners[npc.ID] = true
	}
	for _, it := range carried {
		owners[it.ID] = true
	}

	seen := map[string]bool{}
	out := []string{}
	for _, t := range all {
		if !owners[t.OwnerID] || seen[t.Slug] {
			continue
		}
		seen[t.Slug] = true
		out = append(out, t.Slug)
	}
	sort.Strings(out)
	return out
}

func (s *SessionService) itemHandles(
	ctx context.Context, campaignID, ownerID string,
) ([]store.Item, []agents.ItemHandle) {
	items, states := s.carriedBy(ctx, campaignID, ownerID, agents.MaxItemHandles)
	handles := make([]agents.ItemHandle, 0, len(items))
	for _, it := range items {
		handles = append(handles, agents.ItemHandle{ID: it.ID, Name: it.Name, States: states[it.ID]})
	}
	return items, handles
}

// consequencesOf turns applied effects into something a prose agent can write from.
//
// Two jobs. Names, because an effect carries a store id and a prompt must never see one — and
// resolving them HERE rather than at read time is what keeps the line legible after a walk-on
// has been pruned, the same argument that put a speaker's name on a turn.
//
// And pairing. The wound ladder replaces rather than stacks, so `grazed → wounded` arrives as a
// remove and an add together; handing both over as separate facts would ask for a beat about
// somebody ceasing to be grazed AND becoming wounded, which is one event described as two and
// reads as a contradiction. An owner that gained something is therefore reported only on what
// they gained. A removal with no add beside it is a real event on its own — a condition lifted
// is worth a sentence — so it survives.
func consequencesOf(
	effects []rules.Effect, pc store.Character, npcs []store.Character,
	place store.Place, items []store.Item, lang string,
) []agents.Consequence {
	// nameOfOwner, not nameOf: worldtick.go declares a package-level nameOf(string) string that
	// strips a " (" suffix off a description. Same signature, unrelated meaning — so a closure
	// called nameOf works today only because it shadows that one, and would bind to it silently
	// the day somebody deletes this line.
	nameOfOwner := func(id string) string {
		if id == pc.ID {
			return pc.Name
		}
		if npc, ok := findByID(npcs, id); ok {
			return npc.Name
		}
		// The room. Named here even though the referee that asked for it never saw the name —
		// the Narrator already has the place by name from PlaceBlock, and a beat told "is now
		// on fire" with nobody it is true of would attach the fire to a person.
		if place.ID != "" && id == place.ID {
			return place.Name
		}
		// A thing. Its own name rather than its owner's possessive, because an item name is
		// already a description — "a plain sword is now broken" reads, and "Kell's a plain
		// sword" does not. Without this branch a state the engine has committed to the
		// database reaches the prose by no route at all, which is the defect turns.effects
		// exists to fix, one owner kind later.
		for _, it := range items {
			if it.ID == id {
				return it.Name
			}
		}
		// Somebody the cast no longer holds. Nothing is invented to cover for them: a beat
		// told to describe a change to a person nobody can name would name one.
		return ""
	}
	// Which catalog explains a slug depends on whose it was, exactly as it does when the op is
	// normalized. Asking the condition catalog what `on-fire` means finds nothing, and the
	// answer would be "not good for them" by default — accidentally right, for the wrong
	// reason, and wrong the moment the room gains something that helps.
	meaning := func(ownerID, slug string) (label string, good bool) {
		if place.ID != "" && ownerID == place.ID {
			if c, ok := rules.CanonicalPlaceCondition(slug); ok {
				return rules.PlaceConditionLabel(slug, lang), c.Polarity > 0
			}
			return rules.PlaceConditionLabel(slug, lang), false
		}
		for _, it := range items {
			if it.ID == ownerID {
				// Every entry in that catalog is negative, so `good` is false either way — but
				// it is read from the catalog rather than hardcoded, because the day somebody
				// adds a positive one is the day a hardcoded false starts lying.
				c, ok := rules.CanonicalItemState(slug)
				return rules.ItemStateLabel(slug, lang), ok && c.Polarity > 0
			}
		}
		if c, ok := rules.Canonical(slug); ok {
			return rules.CanonicalLabel(slug, lang), c.Polarity > 0
		}
		return rules.CanonicalLabel(slug, lang), false
	}

	gained := map[string]bool{}
	for _, e := range effects {
		if e.Op == rules.OpAdd {
			gained[e.OwnerID] = true
		}
	}

	out := make([]agents.Consequence, 0, len(effects))
	for _, e := range effects {
		who := nameOfOwner(e.OwnerID)
		if who == "" {
			continue
		}
		switch e.Op {
		case rules.OpAdd:
			out = append(out, agents.Consequence{Who: who, Label: e.Tag.Label, Good: e.Tag.Polarity > 0})
		case rules.OpRemove:
			if gained[e.OwnerID] {
				continue // the other half of a ladder step; the add says it better
			}
			// A remove carries no Tag, so the wording and the polarity both come from the
			// catalog — which is the authority on both anyway, and the only place a removed
			// tag's meaning still exists once the row is retired. An unknown slug falls back
			// to itself, which reads as a game term but is better than dropping the fact.
			label, good := meaning(e.OwnerID, e.Slug)
			out = append(out, agents.Consequence{
				Who: who, Label: label, Gone: true, Good: good,
			})
		}
	}
	return out
}

// walkOn returns the character of this name, creating them if the cast has none.
//
// Deduplicated by name because the two callers see the same road-thief differently: the
// referee is answering the player's "the bandit" while the router is answering "bandit", and
// creating one character per phrasing would fill a scene with strangers who are all the same
// person.
func (s *SessionService) walkOn(ctx context.Context, campaignID, name string) (store.Character, error) {
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return store.Character{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	for _, npc := range npcs {
		if agents.SameName(npc.Name, name) {
			return npc, nil
		}
	}
	if pc, err := s.st.PlayerCharacter(ctx, campaignID); err == nil && agents.SameName(pc.Name, name) {
		// The story does not get to invent a second version of the player.
		return store.Character{}, apperr.New(apperr.CodeInvalidInput, "that is the player")
	}

	walkOn, err := s.st.CreateWalkOn(ctx, campaignID, name)
	if err != nil {
		return store.Character{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	return walkOn, nil
}

// vocabulary is the campaign's condition slugs plus the built-in catalog, deduplicated.
// Passed to the agent so it reuses an existing slug rather than coining a synonym.
//
// The narrowing is store.TagVocabulary's, not this function's: all four catalogs are written
// into one `tags` table, and a referee offered `pitch-dark` for a person will eventually put
// it there. Nothing here may widen it back — a slug this list carries is one the referee can
// write onto a character, and NormalizeOp keeps an off-catalog slug rather than dropping it.
// The register narrows the built-in half and nothing else. The slugs a campaign has actually
// USED come back whatever the register says: they are already on rows, so withholding them
// would leave the referee unable to name a condition it can plainly see on the sheet, and
// coining a synonym for it is exactly what this list exists to prevent.
func (s *SessionService) vocabulary(ctx context.Context, campaignID, register string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, slug := range rules.CatalogSlugsFor(register) {
		if !seen[slug] {
			seen[slug] = true
			out = append(out, slug)
		}
	}
	used, err := s.st.TagVocabulary(ctx, campaignID)
	if err != nil {
		return out // the catalog alone is still useful
	}
	for _, slug := range used {
		if !seen[slug] {
			seen[slug] = true
			out = append(out, slug)
		}
	}
	sort.Strings(out)
	return out
}
