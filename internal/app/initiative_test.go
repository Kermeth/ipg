package app

import (
	"testing"

	"ipg/internal/agents"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// The world's own dice, and the seam underneath them.
//
// The seam is the part worth the most care. `agents.PlayerHandle` and `rules.OwnerActor` are
// both the string "actor", and while the prompt showed the PLAYER under that handle and
// somebody else could be doing the acting, the two pointed at different people — so a referee
// doing exactly what the prompt taught it and writing `owner: actor` put the cost on the wrong
// character. Silently, with the sheet as the only evidence. Nothing about that failure is
// visible in the prose, which is why it gets a test rather than a comment.

// initiativeCast puts a campaign, a player and one NPC in place.
func initiativeCast(t *testing.T) (*SessionService, *store.Store, store.Campaign, store.Character, store.Character) {
	t.Helper()
	s, st, ctx := newSessionService(t)
	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	guard, err := st.CreateNPC(ctx, c.ID, "Gate Guard", "A guard.", "Flat.")
	if err != nil {
		t.Fatal(err)
	}
	return s, st, c, pc, guard
}

// Every guard on the trigger, and each one removes a case rather than arguing with it.
func TestInitiativeGuards(t *testing.T) {
	guard := store.Character{ID: "chr_guard", Name: "Gate Guard"}
	present := []store.Character{guard}
	live := store.Step{ID: "stp_1", ActorID: guard.ID, Intent: "raise the alarm", Attempt: true}

	t.Run("a plan step somebody present is attempting rolls", func(t *testing.T) {
		att, ok := initiativeFrom(live, present, false)
		if !ok {
			t.Fatal("the world did not roll for a step it meant to attempt")
		}
		if att.Actor.ID != guard.ID {
			t.Errorf("actor = %q, want the guard", att.Actor.ID)
		}
		if !att.Pin {
			t.Error("the actor is not pinned, so the referee could reassign the guard's own attempt")
		}
	})

	t.Run("not on a beat the player already rolled", func(t *testing.T) {
		// One roll per beat. A beat has a move and a roll competing for two to four sentences,
		// and two verdicts in one re-opens the band-fidelity defect three prompt revisions
		// went into closing.
		if _, ok := initiativeFrom(live, present, true); ok {
			t.Error("the world rolled on a beat that already had dice in it")
		}
	})

	t.Run("not for a step that simply happens", func(t *testing.T) {
		step := live
		step.Attempt = false
		if _, ok := initiativeFrom(step, present, false); ok {
			t.Error("the tide rolled to come in")
		}
	})

	t.Run("not for somebody who is not here", func(t *testing.T) {
		// A mention is not a summons; that finding cost this codebase a milestone.
		if _, ok := initiativeFrom(live, nil, false); ok {
			t.Error("somebody who left the room swung at the player")
		}
	})

	t.Run("not with nobody attempting it", func(t *testing.T) {
		step := live
		step.ActorID = ""
		if _, ok := initiativeFrom(step, present, false); ok {
			t.Error("a check was built with nobody holding the dice")
		}
	})

	t.Run("not for a step the beat did not advance", func(t *testing.T) {
		if _, ok := initiativeFrom(store.Step{}, present, false); ok {
			t.Error("the world rolled off a beat that advanced no step at all")
		}
	})
}

// What the referee reads instead of a player's line: named and third person, this app's rule
// everywhere — a prompt that says "them" makes a model aim at whoever the surrounding text
// mentioned.
func TestInitiativeTextNamesThePerson(t *testing.T) {
	got := initiativeText("Gate Guard", "raise the alarm")
	if got != "Gate Guard tries to raise the alarm." {
		t.Errorf("text = %q", got)
	}
	if initiativeText("Gate Guard", "") == "" {
		t.Error("a step with no intent produced nothing for the referee to read")
	}
	// A planner that ended its clause with a full stop must not produce two.
	if got := initiativeText("Gate Guard", "raise the alarm."); got != "Gate Guard tries to raise the alarm." {
		t.Errorf("text = %q, want one full stop", got)
	}
}

// THE SEAM. With an NPC attempting, `actor` has to mean the NPC on both sides of the boundary:
// the handle the referee is shown, and the owner rules.Resolve writes against.
func TestActorMeansTheAttempterOnBothSides(t *testing.T) {
	s, st, c, pc, guard := initiativeCast(t)
	ctx := t.Context()

	att := attempt{Actor: guard, Text: initiativeText(guard.Name, "raise the alarm"), Pin: true}

	// The referee's own view of the scene.
	in, err := s.gatherCheck(ctx, c.ID, c, pc, store.Place{}, []store.Character{guard}, att)
	if err != nil {
		t.Fatal(err)
	}
	// The player is an entity the guard can act ON. Left out, an attack on the player would
	// resolve its target to `actor` — now the guard — and the guard would swing at himself.
	found := false
	for _, e := range in.Scene {
		if e.ID == pc.ID {
			found = true
		}
		if e.ID == guard.ID {
			t.Error("the attempter is offered as one of his own possible targets")
		}
	}
	if !found {
		t.Fatal("the player is not in the scene, so the guard has nobody to act on")
	}

	// And the consequence side. A cost the referee pre-commits against `actor` must land on
	// the guard, because that is who the prompt showed under that handle.
	plan := agents.CheckPlan{
		Kind:   rules.KindAttack,
		Actor:  guard.ID,
		Target: pc.ID,
		OnMiss: []rules.TagOp{
			{Op: rules.OpAdd, Owner: rules.OwnerActor, Slug: "exposed",
				Polarity: -1, Scope: rules.ScopeScene},
		},
	}
	parts, err := s.checkRequest(ctx, c.ID, c, pc, store.Place{}, []store.Character{guard},
		[]store.Character{guard}, plan, att, 0)
	if err != nil {
		t.Fatal(err)
	}
	if parts.Request.Actor.ID != guard.ID {
		t.Fatalf("the request's actor is %q, want the guard", parts.Request.Actor.ID)
	}
	if parts.Request.Target == nil || parts.Request.Target.ID != pc.ID {
		t.Fatalf("the request's target is %+v, want the player", parts.Request.Target)
	}
	if parts.ActorID != guard.ID || parts.ActorName != guard.Name {
		t.Errorf("the readout will name %q as the roller, want the guard", parts.ActorName)
	}

	// Resolve it and read where the miss branch actually lands. This is the assertion the
	// whole file exists for.
	res := rules.Resolve(rules.Request{
		Kind: plan.Kind, Seed: c.Seed, Turn: 0,
		Actor:        parts.Request.Actor,
		Target:       parts.Request.Target,
		Consequences: rules.Consequences{OnMiss: plan.OnMiss, OnPartial: plan.OnMiss, OnFull: plan.OnMiss},
	})
	if len(res.Effects) == 0 {
		t.Fatal("the pre-committed consequence resolved to nothing")
	}
	for _, e := range res.Effects {
		if e.OwnerID != guard.ID {
			t.Errorf("a cost the referee wrote against %q landed on %q, want the guard %q",
				rules.OwnerActor, e.OwnerID, guard.ID)
		}
	}
	_ = st
}

// A pinned actor is not the referee's to reassign, and the Go side holds even when KoboldCpp
// silently discards the grammar that was supposed to make it unemittable.
func TestAPinnedActorSurvivesARefereeThatIgnoresIt(t *testing.T) {
	s, _, c, pc, guard := initiativeCast(t)
	ctx := t.Context()

	att := attempt{Actor: guard, Text: "Gate Guard tries to raise the alarm.", Pin: true}
	// The referee answering with the player as the actor, which the grammar should have made
	// impossible — this is what happens when it did not.
	plan := agents.CheckPlan{Kind: rules.KindAttack, Actor: pc.ID, Target: pc.ID}

	parts, err := s.checkRequest(ctx, c.ID, c, pc, store.Place{}, []store.Character{guard},
		[]store.Character{guard}, plan, att, 0)
	if err != nil {
		t.Fatal(err)
	}
	if parts.Request.Actor.ID != guard.ID {
		t.Fatalf("a pinned attempt was reassigned to %q", parts.Request.Actor.ID)
	}
}

// Unpinned, the referee still may reassign — that is the mend case, and it must not have been
// broken by pinning.
func TestUnpinnedTheRefereeMayStillHandTheRollToSomebodyElse(t *testing.T) {
	s, st, c, pc, healer := initiativeCast(t)
	ctx := t.Context()

	// The healer has something on her that would count if she were rolling.
	tag := rules.Normalize(rules.Tag{
		Slug: "steady-handed", Polarity: 1, Scope: rules.ScopePermanent, OwnerID: healer.ID,
	}, c.NarrativeLang)
	if _, err := st.AddTag(ctx, c.ID, tag); err != nil {
		t.Fatal(err)
	}

	att := attempt{Actor: pc, Text: "Close this wound for me."}
	plan := agents.CheckPlan{Kind: rules.KindMend, Actor: healer.ID, Target: pc.ID}

	parts, err := s.checkRequest(ctx, c.ID, c, pc, store.Place{}, []store.Character{healer},
		[]store.Character{healer}, plan, att, 0)
	if err != nil {
		t.Fatal(err)
	}
	if parts.Request.Actor.ID != healer.ID {
		t.Fatalf("the referee's reassignment was ignored: actor = %q", parts.Request.Actor.ID)
	}
	// And with HER tags, not the patient's — otherwise the healer rolls with the wounds she is
	// treating counting against her.
	var carries bool
	for _, tg := range parts.Request.Actor.Tags {
		if tg.Slug == "steady-handed" {
			carries = true
		}
	}
	if !carries {
		t.Error("the reassigned actor is rolling with somebody else's tags")
	}
}

// Only ONE of the three feelings crosses over when somebody acts on the player, and which one
// is a semantic argument rather than a convenience.
func TestOnlyClosenessCarriesWhenSomebodyActsOnThePlayer(t *testing.T) {
	s, st, c, pc, npc := initiativeCast(t)
	ctx := t.Context()

	if err := st.SetNPCState(ctx, store.NPCState{
		EntityID: npc.ID, Disposition: -3, Closeness: 3, GoalStatus: store.GoalActive,
	}); err != nil {
		t.Fatal(err)
	}

	att := attempt{Actor: npc, Text: "She reaches for his hand.", Pin: true}
	plan := agents.CheckPlan{Kind: rules.KindSeduce, Actor: npc.ID, Target: pc.ID}
	parts, err := s.checkRequest(ctx, c.ID, c, pc, store.Place{}, []store.Character{npc},
		[]store.Character{npc}, plan, att, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Closeness is a property of the PAIR, so it is as true of her reaching for him as of him
	// reaching for her.
	if parts.Toward.Closeness != 3 {
		t.Errorf("closeness = %d, want 3 — it belongs to the relationship, not to a direction",
			parts.Toward.Closeness)
	}
	// Disposition is NOT. The schema holds how the NPC feels about the player, and
	// Request.Disposition means how the TARGET feels about the ACTOR — the other direction.
	// Carried across, a guard who loathes the player would get -1 on hitting them, which is
	// the wrong sign rather than a smaller version of the right answer.
	if parts.Request.Disposition != 0 {
		t.Errorf("disposition = %d, want 0: the direction the schema holds is not the direction "+
			"the roll needs", parts.Request.Disposition)
	}
	if parts.Request.Standing != 0 {
		t.Errorf("standing = %d, want 0", parts.Request.Standing)
	}
}

// The player's own turn is unchanged: they are the attempter, they are not in their own scene
// list, and their tags are the actor's.
func TestThePlayersOwnTurnIsUnchanged(t *testing.T) {
	s, st, c, pc, npc := initiativeCast(t)
	ctx := t.Context()

	tag := rules.Normalize(rules.Tag{
		Slug: "exhausted", Polarity: -1, Scope: rules.ScopeScene, OwnerID: pc.ID,
	}, c.NarrativeLang)
	if _, err := st.AddTag(ctx, c.ID, tag); err != nil {
		t.Fatal(err)
	}

	att := attempt{Actor: pc, Text: "I put my shoulder to the door."}
	in, err := s.gatherCheck(ctx, c.ID, c, pc, store.Place{}, []store.Character{npc}, att)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range in.Scene {
		if e.ID == pc.ID {
			t.Error("the player is offered as a target of their own attempt")
		}
	}
	var carries bool
	for _, tg := range in.ActorTags {
		if tg.Slug == "exhausted" {
			carries = true
		}
	}
	if !carries {
		t.Error("the player's own tags are not the actor's tags on their own turn")
	}
}
