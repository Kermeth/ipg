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
func (s *SessionService) feelingsToward(
	ctx context.Context, campaignID, targetID string,
) (standing, disposition int) {
	if targetID == "" {
		return 0, 0
	}
	if state, err := s.st.NPCState(ctx, targetID); err == nil {
		disposition = state.Disposition
	}
	if factions, err := s.st.FactionsOf(ctx, campaignID, targetID); err == nil && len(factions) > 0 {
		// One membership's worth. Summing them would let a well-connected NPC carry three
		// standings into a single roll, which no other input to the dice can do.
		standing, _ = s.st.StandingWith(ctx, campaignID, factions[0].ID)
	}
	return standing, disposition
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

// resolveCheck runs a skill check: ask the agent which tags apply and what each band costs,
// roll, apply the winning branch, and return the readout for the Narrator.
//
// The agent commits to consequences for all three bands before the dice are rolled, so it
// states the stakes without knowing the result. Go owns the arithmetic and the state change.
func (s *SessionService) resolveCheck(
	ctx context.Context, campaignID string, c store.Campaign, pc store.Character,
	place store.Place, cast, present []store.Character, input string,
) (checkResult, error) {
	client := s.settings.koboldClient()
	if client == nil {
		return checkResult{}, apperr.New(apperr.CodeNoModel, "no model")
	}

	actorTags, err := s.st.EffectiveTags(ctx, campaignID, pc.ID)
	if err != nil {
		return checkResult{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	// Everything in the campaign that is not the player character is a potential target, and
	// everyone's gear counts: an armoured bandit is harder to hit whether the armour is a tag
	// somebody wrote or a coat they are wearing.
	byOwner, err := s.st.AllEffectiveTags(ctx, campaignID)
	if err != nil {
		return checkResult{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	delete(byOwner, pc.ID)
	// The cast, not the tag owners. Building this list from tags meant an NPC who had none
	// yet never appeared as a possible target — and an op owned by "target" is rejected when
	// there is no target, so a bandit could never take their FIRST wound. Every attack on
	// anyone unmarked silently did nothing.
	//
	// Read off turnContext rather than queried again. This was a third read of store.NPCs
	// inside one Submit, and the presentAmong below it was byte-identical to the one the turn
	// loop had already run — two lists that had to agree about who may be acted upon, computed
	// twice off two separate reads.
	npcs := cast
	// Who is in THIS scene, not who the campaign has ever held. The prompt's heading has said
	// "Others present" since M0 and the list under it was the whole cast, so a guard the
	// player robbed three scenes ago was offered as a target every turn — and a line merely
	// RECOUNTING that robbery could be answered by rolling against him. An entity list is a
	// list of things that can be swung at, and somebody two districts away is not one.
	//
	// RailLimit rather than MaxPressures: the pressure block is a prompt budget for what four
	// people want, but this list decides what may be acted upon at all, and it must not be
	// narrower than the cast the rail is showing the player next to the text box.
	scene := make([]agents.SceneEntity, 0, len(present))
	for _, npc := range present {
		scene = append(scene, agents.SceneEntity{ID: npc.ID, Name: npc.Name, Tags: byOwner[npc.ID]})
	}

	// The room, as slugs and nothing else. It is deliberately NOT in `scene`: an entity list
	// is a list of things that can be swung at, and a referee offered "the Copper Kettle
	// (id: t3)" will target the building.
	placeSlugs := []string{}
	placeConditions, err := s.st.ActiveTags(ctx, campaignID, place.ID)
	if err != nil {
		return checkResult{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	for _, t := range placeConditions {
		placeSlugs = append(placeSlugs, t.Slug)
	}

	// What a roll may make true of the room, offered only when there is a room. A scene set
	// nowhere named has no row for a condition to attach to, so Resolve would reject the op —
	// and a prompt that invites an answer the engine then throws away is a prompt teaching the
	// model to waste tokens.
	placeVocabulary := []string{}
	if place.ID != "" {
		placeVocabulary = rules.PlaceConditionSlugs()
	}

	// What a roll may ruin. The player's things only, and the vocabulary comes with them — an
	// empty list removes both the handles from the grammar and the paragraph offering them, so
	// a character carrying nothing gets exactly the prompt this agent had before items existed.
	carried, handles := s.itemHandles(ctx, campaignID, pc.ID)
	itemVocabulary := []string{}
	if len(handles) > 0 {
		itemVocabulary = rules.ItemStateSlugs()
	}

	// What a roll may take AWAY, which is a narrower thing than what is true.
	//
	// `remove` UPDATEs the tags table (store.ApplyEffects), and a GRANTED tag has no row there
	// — an item's mechanical arm is composed at read time and never written. So a removal aimed
	// at one matches zero rows, never reaches `landed`, and the aftermath block stays honest and
	// says nothing: a silent no-op on a turn whose prose is then free to describe a coat being
	// ruined that the sheet still calls clean. The outfit conditions made it reachable, because
	// the referee is shown EFFECTIVE tags and will reach for `remove armoured` on a miss.
	//
	// The fix is this codebase's own discipline three times over — AllowedMoves, StayHandle,
	// the item handles above — remove the cheap wrong alternative rather than argue with it in
	// words. Only these slugs may be named by a `remove`, enumerated into the grammar for this
	// one call, so a removal that could never land is UNEMITTABLE rather than merely discarded.
	//
	// Gathered across every owner the referee can aim at: the actor, everyone present, the room
	// and the things carried. One query, the AllEffectiveTags pattern, and its written half —
	// AllActiveTags is exactly "what has a row", which is exactly what remove can reach.
	removable := s.removableSlugs(ctx, campaignID, pc.ID, place.ID, present, carried)

	plan, err := agents.NewSkillCheck(client).Plan(ctx, agents.SkillCheckInput{
		NarrativeLang:   c.NarrativeLang,
		ActorName:       pc.Name,
		ActorID:         pc.ID,
		ActorTags:       actorTags,
		Scene:           scene,
		Vocabulary:      s.vocabulary(ctx, campaignID),
		PlaceConditions: placeSlugs,
		PlaceVocabulary: placeVocabulary,
		Items:           handles,
		ItemVocabulary:  itemVocabulary,
		Removable:       removable,
		PlayerInput:     input,
	})
	if err != nil {
		return checkResult{}, err
	}

	// The referee named someone the cast has never held — a character the Narrator introduced
	// in prose. Bring them into being now, so the blow has somewhere to land. They are marked
	// ephemeral and forgotten at scene end unless the story keeps them.
	//
	// Unless the cast DOES hold them and this scene does not. walkOn deduplicates by name, so
	// without this the narrowed list above buys nothing: the referee answers "the guard", no
	// handle matches, ProposedName says it is a usable name, and walkOn hands back the very
	// row that was left out of the prompt on purpose. An absent target resolves to none, which
	// is what an action on nobody in particular has always resolved to — the roll still
	// happens, and the consequences owned by "target" are dropped by resolveOps.
	if plan.Target == "" && plan.NewTarget != "" && !offstage(npcs, present, plan.NewTarget) {
		if walkOn, err := s.walkOn(ctx, campaignID, plan.NewTarget); err == nil {
			plan.Target = walkOn.ID
		}
	}

	// Whoever is actually attempting this. The referee names them and mostly names the player;
	// when it names somebody else — a healer asked to close a wound, a smith asked to mend a
	// blade — the roll becomes theirs, with their tags, and it can fail like any other.
	//
	// rules.Resolve has always supported this: the removed tactics code resolved every enemy
	// attack with the NPC as actor. Nothing in the turn loop ever built one, so an NPC could
	// be asked to do something and the only roll constructible was the player doing it to
	// themselves.
	// The player's own tags, kept before `actorTags` can be reassigned: the player is a
	// possible TARGET now, and byOwner has had them deleted from it.
	playerTags := actorTags

	actorID, actorName := pc.ID, pc.Name
	if npc, ok := findByID(npcs, plan.Actor); ok && plan.Actor != pc.ID {
		actorID, actorName = npc.ID, npc.Name
		// Their tags, not the player's — otherwise the healer rolls with the patient's wounds
		// counting against them, which is the wrong sign on the wrong person.
		actorTags = byOwner[npc.ID]
	}

	tagsOf := func(id string) []rules.Tag {
		if id == pc.ID {
			return playerTags
		}
		return byOwner[id]
	}

	target := &rules.Participant{ID: plan.Target, Tags: tagsOf(plan.Target)}
	if plan.Target == "" {
		target = nil // an action on nobody in particular, like forcing a door
	}

	riders, err := s.st.ActiveRiders(ctx, campaignID)
	if err != nil {
		return checkResult{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	// The room's conditions ride along as world rules rather than as tags on either
	// participant. On the actor they would be optional — the referee has to notice and name
	// them — and on both sides they cancel exactly, because a target's tags invert. Appended
	// after the authored riders so a place can never displace one.
	//
	// Which of them fire depends on plan.Kind, which the referee has just decided: a fire
	// hinders running and leaves the talking alone. See rules.PlaceRiders.
	riders = append(riders, rules.PlaceRiders(placeConditions)...)

	// How the target feels about the person acting on them. Skipped when the target IS the
	// player: the app models NPCs' feelings toward the player and not the reverse, so reading a
	// disposition row here would find none — and reading the player's standing with their own
	// faction would apply a modifier that means nothing.
	standing, disposition := 0, 0
	if plan.Target != pc.ID {
		standing, disposition = s.feelingsToward(ctx, campaignID, plan.Target)
	}

	res := rules.Resolve(rules.Request{
		Kind: plan.Kind, Seed: c.Seed, Turn: c.TurnCounter,
		Actor:       rules.Participant{ID: actorID, Tags: actorTags},
		Target:      target,
		ActorSlugs:  plan.ActorTags,
		TargetSlugs: plan.TargetTags,
		Standing:    standing,
		Disposition: disposition,
		// What `owner: "scene"` resolves to. Empty is the honest answer for a scene set
		// nowhere named, and resolveOps rejects the op rather than inventing an owner.
		PlaceID:      place.ID,
		Rules:        riders,
		Consequences: plan.Consequences(),
	})

	// LANDED, not proposed. A referee that answers `wounded` for somebody already wounded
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
	// app. The chronicler refreshes it at scene end; until then the standing explanation is
	// still the true one for most of the feeling.
	//
	// Best-effort, like the walk-on above it: a feeling that fails to move must not cost the
	// player the roll it came from.
	if res.DispositionShift != 0 && actorID == pc.ID && plan.Target != "" && plan.Target != pc.ID {
		_ = s.st.AdjustDisposition(ctx, plan.Target, res.DispositionShift, "")
	}
	// The target as a NAME. The referee answers with a handle, resolveTarget turns that into
	// a store id, and neither is a thing to show a player — least of all a walk-on's id, which
	// may not name anybody by the time the scene ends.
	targetName := ""
	switch {
	case plan.Target == "":
	case plan.Target == pc.ID:
		targetName = pc.Name
	default:
		if named, ok := findByID(npcs, plan.Target); ok {
			targetName = named.Name
		}
	}

	// The actor's name only when it was not the player, matching Detail.Actor's contract.
	rolledBy := ""
	if actorID != pc.ID {
		rolledBy = actorName
	}
	detail := rules.Describe(plan.Kind, rolledBy, targetName, res)
	return checkResult{
		Readout:   rules.Readout(res),
		Aftermath: agents.AftermathBlock(consequencesOf(landed, pc, npcs, place, carried, c.NarrativeLang)),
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
	ctx context.Context, campaignID, actorID, placeID string,
	present []store.Character, carried []store.Item,
) []string {
	all, err := s.st.AllActiveTags(ctx, campaignID)
	if err != nil {
		return nil
	}
	owners := map[string]bool{actorID: true}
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
func (s *SessionService) vocabulary(ctx context.Context, campaignID string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, slug := range rules.CatalogSlugs() {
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
