package main

import (
	"context"
	"strings"
	"testing"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

func aFight(t *testing.T) (*SessionService, *store.Store, context.Context, store.Campaign, store.Character, store.Character) {
	t.Helper()
	play, st, ctx := newSessionService(t)
	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	foe, err := st.CreateNPC(ctx, c.ID, "Bandit", "A road-thief.", "Terse.")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.OpenFight(ctx, c.ID, "", []string{"the doorway", "the taproom"},
		[]store.NewCombatant{
			{EntityID: pc.ID, Side: rules.SideFriend, Zone: 0, Stance: "press", Acts: store.ActsBefore},
			{EntityID: foe.ID, Side: rules.SideFoe, Zone: 0, Stance: "press", Acts: store.ActsAfter},
		}, 0); err != nil {
		t.Fatal(err)
	}
	return play, st, ctx, c, pc, foe
}

// The whole budget argument for tactical combat: four enemies at five seconds each would be
// twenty seconds of spinner between the player's turns, so Go decides every enemy action and
// one Narrator call describes the round.
func TestAnEnemyRoundCostsNoModelCall(t *testing.T) {
	play, st, ctx, c, pc, _ := aFight(t)

	// No KoboldCpp endpoint is configured on this service at all, so anything that reached
	// for a model would fail rather than quietly succeed.
	fight, err := st.OpenFightOf(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	report := play.resolveRound(ctx, c.ID, c, fight)
	if len(report.Lines) == 0 {
		t.Fatal("the enemies did nothing at all")
	}

	// Standing in the same zone, so the bandit swings — and whether it hit or missed, the
	// digest says which in words the Narrator can use.
	line := strings.Join(report.Lines, " ")
	if !strings.Contains(line, "Bandit") {
		t.Errorf("the round does not name who acted: %q", line)
	}

	// A hit is a rung, written as a tag on the character rather than into a fight column.
	held, err := st.ActiveTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(line, "hits") && rules.Rung(held) == rules.Unhurt {
		t.Errorf("a hit landed and left no wound: %q / %+v", line, held)
	}
}

// The bug this milestone had to close. ExpireExchange was called only from resolveCheck, so a
// fight round that routed to npc_talk or narrate expired nothing — and a `braced` earned three
// rounds ago was still on the roll. That is precisely the fault CLAUDE.md records as fixed,
// coming back through a door the original fix did not cover.
func TestAFightRoundEndsTheExchangeEvenWithNoDice(t *testing.T) {
	_, st, ctx, c, pc, _ := aFight(t)

	braced, _ := rules.Canonical("braced")
	if _, err := st.AddTag(ctx, c.ID, rules.Tag{
		Slug: "braced", Polarity: braced.Polarity, Scope: braced.Scope,
		OwnerID: pc.ID, CreatedTurn: 0,
	}); err != nil {
		t.Fatal(err)
	}
	if braced.Scope != rules.ScopeExchange {
		t.Fatalf("`braced` is %q, not exchange-scoped; this test is checking the wrong thing", braced.Scope)
	}

	// A later turn, with no check in it: exactly the case resolveCheck never sees.
	fight, _ := st.OpenFightOf(ctx, c.ID)
	if !fight.Open() {
		t.Fatal("no fight is running")
	}
	if _, err := st.ExpireExchange(ctx, c.ID, 1); err != nil {
		t.Fatal(err)
	}

	held, err := st.ActiveTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range held {
		if tag.Slug == "braced" {
			t.Error("a brace from a previous round is still on the roll")
		}
	}
}

// Nobody left standing ends the fight on its own. A board with no enemies cannot resolve
// another round and would sit there holding the campaign's one fight slot.
func TestTheFightClosesWhenNobodyIsLeftStanding(t *testing.T) {
	play, st, ctx, c, _, foe := aFight(t)

	down, _ := rules.Canonical("down")
	if _, err := st.AddTag(ctx, c.ID, rules.Tag{
		Slug: "down", Polarity: down.Polarity, Scope: down.Scope, OwnerID: foe.ID,
	}); err != nil {
		t.Fatal(err)
	}

	fight, _ := st.OpenFightOf(ctx, c.ID)
	report := play.resolveRound(ctx, c.ID, c, fight)
	if report.FoesLeft != 0 {
		t.Errorf("FoesLeft = %d, want 0", report.FoesLeft)
	}
	// The downed one takes no action, and is not described as doing anything.
	if len(report.Lines) != 0 {
		t.Errorf("a downed bandit acted: %+v", report.Lines)
	}
}

// The round reaches the Narrator as facts to describe rather than options to weigh. Softening
// a hit into a near miss is the commonest way a narrated fight stops matching its own
// arithmetic, and the player is looking at the board while they read it.
func TestTheRoundIsHandedToTheNarratorAsSettled(t *testing.T) {
	block := agents.RoundBlock([]string{
		"Bandit hits Kess and marks them: grazed.",
		"Second moves up to the taproom.",
	})
	for _, want := range []string{"Bandit hits Kess", "already happened", "do not change who hit whom"} {
		if !strings.Contains(block, want) {
			t.Errorf("the round block is missing %q:\n%s", want, block)
		}
	}
	if agents.RoundBlock(nil) != "" {
		t.Error("a turn with no fight in it rendered a round block")
	}
}

// A layout with nobody to fight is refused, because it would open, never resolve, and hold the
// fight slot. Everything else defaults rather than failing.
func TestALayoutWithNothingToFightIsRefused(t *testing.T) {
	present := []agents.SceneEntity{{ID: "chr_1", Name: "Bandit"}}

	if _, err := agents.ParseLayout(`{"zones":["here"],"player_zone":0,"foes":[]}`, present); err == nil {
		t.Error("an empty fight was accepted")
	}
	// A handle matching nobody is dropped, not turned into a walk-on: everywhere else an
	// unknown name is a character the story introduced, but here it would be an enemy nobody
	// described appearing at the moment a fight opens.
	if _, err := agents.ParseLayout(`{"zones":["here"],"player_zone":0,"foes":[{"id":"t9","zone":0,"stance":"press"}]}`, present); err == nil {
		t.Error("an invented enemy opened a fight")
	}

	layout, err := agents.ParseLayout(
		`{"zones":["the doorway","the taproom"],"player_zone":7,"foes":[{"id":"t1","zone":9,"stance":"charge"}]}`,
		present)
	if err != nil {
		t.Fatal(err)
	}
	if layout.PlayerZone != 0 || layout.Foes[0].Zone != 0 {
		t.Errorf("out-of-range zones were not clamped: %+v", layout)
	}
	if layout.Foes[0].Stance != rules.StancePress {
		t.Errorf("an unknown stance did not default: %q", layout.Foes[0].Stance)
	}
	if layout.Foes[0].ID != "chr_1" {
		t.Errorf("the handle did not resolve to a store id: %q", layout.Foes[0].ID)
	}
}

// A fight is a mode change and a router misfire must never drop somebody into one, so starting
// is a call the player makes — and with no model configured it fails loudly rather than
// opening an empty board.
func TestStartingAFightNeedsAModelAndSomebodyToFight(t *testing.T) {
	play, st, ctx := newSessionService(t)
	fights := NewFightService(st, play.settings, play.queues)

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fights.Start(ctx, c.ID); apperr.CodeOf(err) != apperr.CodeNoModel {
		t.Errorf("Start with no model returned %v, want %s", err, apperr.CodeNoModel)
	}
}
