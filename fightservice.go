package main

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// FightView is the board, as the play screen renders it.
type FightView struct {
	// Open is false when nothing is running, which is most of the time. The zero value of
	// everything else is then meaningless and the screen shows no board.
	Open  bool     `json:"open"`
	Zones []string `json:"zones"`
	// Standing lists everyone in the fight, friends first then by zone.
	Standing []FighterView `json:"standing"`
	// Stances is the vocabulary, from Go so the UI keeps no copy.
	Stances []string `json:"stances"`
}

// FighterView is one combatant, with the display state the board needs.
type FighterView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Side string `json:"side"`
	Zone int    `json:"zone"`
	// Stance is what they mean to do, and Hurt is how far up the wound ladder they are —
	// read from their tags, not from a column, so it is the same wound their sheet shows.
	Stance string `json:"stance"`
	Hurt   string `json:"hurt"`
	Down   bool   `json:"down"`
}

// FightService opens, resolves and closes fights.
//
// Everything about an enemy's behaviour is decided in internal/rules, deterministically, and
// the one model call in here lays a fight out once when it starts. The round itself is
// resolved by SessionService as part of an ordinary turn, because a round IS a turn.
type FightService struct {
	st       *store.Store
	settings *SettingsService
	queues   *modelQueues
}

// NewFightService builds the service.
func NewFightService(st *store.Store, settings *SettingsService, queues *modelQueues) *FightService {
	return &FightService{st: st, settings: settings, queues: queues}
}

// View loads the board.
func (s *FightService) View(ctx context.Context, campaignID string) (FightView, error) {
	view := FightView{Zones: []string{}, Standing: []FighterView{}, Stances: stanceNames()}
	fight, err := s.st.OpenFightOf(ctx, campaignID)
	if err != nil {
		return view, apperr.Wrap(apperr.CodeStorage, err)
	}
	if !fight.Open() {
		return view, nil
	}
	view.Open, view.Zones = true, fight.Zones

	combatants, err := s.st.Combatants(ctx, fight.ID)
	if err != nil {
		return view, apperr.Wrap(apperr.CodeStorage, err)
	}
	names := s.namesOf(ctx, campaignID)
	tags, err := s.st.AllEffectiveTags(ctx, campaignID)
	if err != nil {
		tags = map[string][]rules.Tag{}
	}
	for _, c := range combatants {
		rung := rules.Rung(tags[c.EntityID])
		view.Standing = append(view.Standing, FighterView{
			ID: c.EntityID, Name: names[c.EntityID], Side: c.Side, Zone: c.Zone,
			Stance: c.Stance, Hurt: hurtLabel(rung), Down: rules.IsDown(tags[c.EntityID]),
		})
	}
	return view, nil
}

// Start opens a fight, asking the model to lay it out.
//
// Confirmed, never automatic: the prose describes violence, the screen offers the affordance,
// the player accepts, and only then does this run. A fight is a mode change and a router
// misfire must never drop somebody into one.
//
// The model call is best-effort in the sense that matters — if it fails, the caller gets an
// error code and the manual path (Add, Move) is still there, which is why the board panel is
// an editable review rather than a read-out.
func (s *FightService) Start(ctx context.Context, campaignID string) (FightView, error) {
	client := s.settings.koboldClient()
	if client == nil {
		return FightView{}, apperr.New(apperr.CodeNoModel, "no KoboldCpp endpoint configured")
	}
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return FightView{}, codedStorageErr(err)
	}
	pc, err := s.st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return FightView{}, codedStorageErr(err)
	}
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return FightView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	if open, err := s.st.OpenFightOf(ctx, campaignID); err == nil && open.Open() {
		return s.View(ctx, campaignID)
	}

	turns, _ := s.st.SceneTurns(ctx, campaignID, scene.ID, 4)
	recent := make([]agents.Exchange, 0, len(turns))
	for _, t := range turns {
		recent = append(recent, agents.Exchange{Role: t.Role, Content: t.Content})
	}

	npcs, _ := s.st.NPCs(ctx, campaignID)
	byOwner, _ := s.st.AllEffectiveTags(ctx, campaignID)
	present := make([]agents.SceneEntity, 0, len(npcs))
	for _, npc := range npcs {
		// Somebody already down is not joining a fight that has not started yet.
		if rules.IsDown(byOwner[npc.ID]) {
			continue
		}
		present = append(present, agents.SceneEntity{ID: npc.ID, Name: npc.Name, Tags: byOwner[npc.ID]})
	}
	if len(present) == 0 {
		return FightView{}, apperr.New(apperr.CodeInvalidInput, "there is nobody here to fight")
	}

	in := agents.SkirmishInput{
		NarrativeLang: c.NarrativeLang, PlayerName: pc.Name,
		Present: present, Recent: recent,
	}
	if place, ok, _ := s.st.ScenePlace(ctx, campaignID, scene.ID); ok {
		in.PlaceName, in.PlaceDescription = place.Name, place.Description
	}

	var layout agents.Layout
	if err := s.queues.For(campaignID).Run(ctx, func(runCtx context.Context) error {
		var err error
		layout, err = agents.NewSkirmish(client).Layout(runCtx, in)
		return err
	}); err != nil {
		return FightView{}, err
	}

	combatants := []store.NewCombatant{{
		EntityID: pc.ID, Side: rules.SideFriend, Zone: layout.PlayerZone,
		Stance: string(rules.StancePress), Acts: store.ActsBefore,
	}}
	for _, f := range layout.Foes {
		combatants = append(combatants, store.NewCombatant{
			EntityID: f.ID, Side: rules.SideFoe, Zone: f.Zone,
			Stance: string(f.Stance), Acts: store.ActsAfter,
		})
	}
	if _, err := s.st.OpenFight(ctx, campaignID, scene.ID, layout.Zones, combatants, c.TurnCounter); err != nil {
		return FightView{}, apperr.Wrap(apperr.CodeInvalidInput, err)
	}
	return s.View(ctx, campaignID)
}

// End closes the running fight.
func (s *FightService) End(ctx context.Context, campaignID, outcome string) error {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return codedStorageErr(err)
	}
	if err := s.st.EndFight(ctx, campaignID, outcome, c.TurnCounter); err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	return nil
}

// Set adds somebody to the running fight or corrects where they are.
//
// The manual path, and it is what makes the skirmish agent optional rather than required: if
// the layout call fails the player ticks the board in by hand, which is why the panel is an
// editable review.
func (s *FightService) Set(ctx context.Context, campaignID, entityID, side string, zone int, stance string) (FightView, error) {
	fight, err := s.st.OpenFightOf(ctx, campaignID)
	if err != nil {
		return FightView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	if !fight.Open() {
		return FightView{}, apperr.New(apperr.CodeInvalidInput, "no fight is running")
	}
	if zone >= len(fight.Zones) {
		zone = len(fight.Zones) - 1
	}
	if err := s.st.SetCombatant(ctx, fight.ID, store.NewCombatant{
		EntityID: entityID, Side: side, Zone: zone, Stance: stance, Acts: store.ActsAfter,
	}); err != nil {
		return FightView{}, apperr.Wrap(apperr.CodeInvalidInput, err)
	}
	return s.View(ctx, campaignID)
}

// Remove takes somebody out of the fight entirely. Not the same as being down, which is a tag
// on them and leaves them on the board to be described.
func (s *FightService) Remove(ctx context.Context, campaignID, entityID string) (FightView, error) {
	fight, err := s.st.OpenFightOf(ctx, campaignID)
	if err != nil {
		return FightView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	if fight.Open() {
		if err := s.st.RemoveCombatant(ctx, fight.ID, entityID); err != nil {
			return FightView{}, apperr.Wrap(apperr.CodeStorage, err)
		}
	}
	return s.View(ctx, campaignID)
}

// namesOf maps character ids to names for display.
func (s *FightService) namesOf(ctx context.Context, campaignID string) map[string]string {
	names := map[string]string{}
	if pc, err := s.st.PlayerCharacter(ctx, campaignID); err == nil {
		names[pc.ID] = pc.Name
	}
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return names
	}
	for _, npc := range npcs {
		names[npc.ID] = npc.Name
	}
	return names
}

func stanceNames() []string {
	out := make([]string, 0, len(rules.ValidStances()))
	for _, s := range rules.ValidStances() {
		out = append(out, string(s))
	}
	return out
}

// hurtLabel is the wound rung as a slug for the UI to translate, empty for unhurt.
func hurtLabel(rung int) string {
	if rung <= rules.Unhurt {
		return ""
	}
	ladder := rules.WoundLadder()
	if rung > len(ladder) {
		rung = len(ladder)
	}
	return ladder[rung-1]
}

// roundReport is one resolved enemy round, ready for the Narrator.
type roundReport struct {
	// Lines is the mechanical digest: one line per enemy, in plain words. The Narrator turns
	// it into prose, which is already its job and the only part of a fight a model is good at.
	Lines []string
	// Downed names whoever ran out of ladder this round, so the caller can end the fight.
	Downed []string
	// FoesLeft is how many enemies are still standing afterwards.
	FoesLeft int
}

// resolveRound runs every enemy's action for one round.
//
// No model call, and that is the budget argument for the whole feature: four enemies at five
// seconds each is twenty seconds of spinner between the player's turns. Go decides, one
// Narrator call describes.
//
// Each attack is an ordinary rules.Resolve with the NPC as actor, so a fight uses the same
// dice, the same modifiers and the same target-tags-invert rule as everything else. A hit
// advances the target one rung; a partial advances them too but the roll's own readout says
// it cost something, which the digest carries into the prose.
func (s *SessionService) resolveRound(ctx context.Context, campaignID string, c store.Campaign, fight store.Fight) roundReport {
	report := roundReport{Lines: []string{}}

	combatants, err := s.st.Combatants(ctx, fight.ID)
	if err != nil {
		return report
	}
	tags, err := s.st.AllEffectiveTags(ctx, campaignID)
	if err != nil {
		tags = map[string][]rules.Tag{}
	}
	names := map[string]string{}
	if pc, err := s.st.PlayerCharacter(ctx, campaignID); err == nil {
		names[pc.ID] = pc.Name
	}
	if npcs, err := s.st.NPCs(ctx, campaignID); err == nil {
		for _, npc := range npcs {
			names[npc.ID] = npc.Name
		}
	}

	board := rules.Board{Zones: fight.Zones}
	index := map[string]int{}
	for _, cb := range combatants {
		index[cb.EntityID] = len(board.Combatants)
		board.Combatants = append(board.Combatants, rules.Combatant{
			ID: cb.EntityID, Side: cb.Side, Zone: cb.Zone,
			Stance: rules.NormalizeStance(cb.Stance), Rung: rules.Rung(tags[cb.EntityID]),
		})
	}

	// Enemies only. The player's action is whatever they just typed, resolved by the ordinary
	// turn; deciding it for them is the one thing this engine must never do.
	for i, cb := range board.Combatants {
		if cb.Side != rules.SideFoe {
			continue
		}
		// One generator per combatant, derived from (seed, turn, index), so a fight replays
		// identically and one enemy's tie-break does not shift another's.
		move := rules.Plan(board, i, rules.NewRNG(c.Seed, c.TurnCounter*1000+i))
		line, downed := s.applyMove(ctx, campaignID, c, fight, board, move, names, tags)
		if line != "" {
			report.Lines = append(report.Lines, line)
		}
		if downed != "" {
			report.Downed = append(report.Downed, downed)
			// The board this round was read once, so a target downed by an earlier enemy has
			// to be marked here or the next one keeps hitting a corpse.
			if idx, ok := index[downed]; ok {
				board.Combatants[idx].Rung = len(rules.WoundLadder())
			}
		}
		if move.Act == rules.ActClose || move.Act == rules.ActWithdraw {
			board.Combatants[i].Zone = move.Zone
		}
	}

	for _, cb := range board.Combatants {
		if cb.Side == rules.SideFoe && cb.Rung < len(rules.WoundLadder()) {
			report.FoesLeft++
		}
	}
	sort.Strings(report.Downed)
	return report
}

// applyMove carries out one enemy's action and returns a line for the digest.
func (s *SessionService) applyMove(
	ctx context.Context, campaignID string, c store.Campaign, fight store.Fight,
	board rules.Board, move rules.Move, names map[string]string, tags map[string][]rules.Tag,
) (string, string) {
	who := names[move.Actor]
	if who == "" {
		who = "someone"
	}

	switch move.Act {
	case rules.ActSkip:
		return "", ""
	case rules.ActHold:
		return who + " holds where they are.", ""
	case rules.ActClose, rules.ActWithdraw:
		_ = s.st.MoveCombatant(ctx, fight.ID, move.Actor, move.Zone, "")
		where := "somewhere else"
		if move.Zone >= 0 && move.Zone < len(board.Zones) {
			where = board.Zones[move.Zone]
		}
		if move.Act == rules.ActClose {
			return who + " moves up to " + where + ".", ""
		}
		return who + " backs off to " + where + ".", ""
	case rules.ActAttack:
		// Fall through.
	default:
		return "", ""
	}

	target := names[move.Target]
	if target == "" {
		target = "them"
	}
	res := rules.Resolve(rules.Request{
		Kind: rules.KindAttack, Seed: c.Seed, Turn: c.TurnCounter,
		Actor:       rules.Participant{ID: move.Actor, Tags: tags[move.Actor]},
		Target:      &rules.Participant{ID: move.Target, Tags: tags[move.Target]},
		ActorSlugs:  slugsOf(tags[move.Actor]),
		TargetSlugs: slugsOf(tags[move.Target]),
	})

	switch res.Outcome.Band {
	case rules.Miss:
		return who + " swings at " + target + " and misses.", ""
	default:
		ops := rules.Advance(tags[move.Target], move.Target)
		if len(ops) == 0 {
			return who + " hits " + target + ", who is already down.", ""
		}
		effects := make([]rules.Effect, 0, len(ops))
		for _, op := range ops {
			effects = append(effects, rules.Effect{
				Op: op.Op, OwnerID: move.Target, Slug: op.Slug, Source: rules.SourceAgent,
				Tag: rules.Tag{
					Slug: op.Slug, Label: op.Label, Polarity: op.Polarity,
					Scope: op.Scope, OwnerID: move.Target, CreatedTurn: c.TurnCounter,
				},
			})
		}
		if _, err := s.st.ApplyEffects(ctx, campaignID, effects, c.TurnCounter); err != nil {
			return who + " lands a blow on " + target + ".", ""
		}
		// Keep the in-memory view in step so the next enemy this round sees the new rung.
		worst := ops[len(ops)-1].Slug
		tags[move.Target] = append(dropSlug(tags[move.Target], ops), rules.Tag{
			Slug: worst, Polarity: -1, Scope: rules.ScopeUntilHealed, OwnerID: move.Target,
		})

		downed := ""
		if worst == rules.WoundLadder()[len(rules.WoundLadder())-1] {
			downed = move.Target
		}
		verb := " and marks them: "
		if res.Outcome.Band == rules.Partial {
			verb = " at a cost, and marks them: "
		}
		return fmt.Sprintf("%s hits %s%s%s.", who, target, verb, strings.ReplaceAll(worst, "-", " ")), downed
	}
}

// slugsOf lists every tag's slug, so an enemy's attack counts everything on both sides.
//
// The referee chooses which tags apply for a PLAYER's check, because a model reading the
// sentence knows whether being cornered is relevant to picking a lock. Nobody is reading an
// enemy's swing, so everything counts — which is simpler, deterministic, and symmetric
// between the two sides of the fight.
func slugsOf(tags []rules.Tag) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		out = append(out, t.Slug)
	}
	return out
}

// dropSlug removes the slugs a set of ops retires.
func dropSlug(tags []rules.Tag, ops []rules.TagOp) []rules.Tag {
	removed := map[string]bool{}
	for _, op := range ops {
		if op.Op == rules.OpRemove {
			removed[op.Slug] = true
		}
	}
	out := tags[:0]
	for _, t := range tags {
		if !removed[t.Slug] {
			out = append(out, t)
		}
	}
	return out
}
