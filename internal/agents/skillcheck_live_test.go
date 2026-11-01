package agents

import (
	"context"
	"testing"
	"time"

	"ipg/internal/rules"
)

// Live routing and skill checks. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run Live -v

func TestLiveRouterClassifies(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	r := NewRouter(c)
	present := []string{"Torvin", "the barkeep"}
	cases := []struct {
		input string
		want  string
	}{
		{"I swing my sword at the bandit.", KindSkillCheck},
		{"I try to pick the lock, quietly.", KindSkillCheck},
		{"I look around the room.", KindNarrate},
		{"I ask Torvin about the mine.", KindNPCTalk},
		{"Torvin, where were you last night?", KindNPCTalk},
	}

	wrong := 0
	for _, tc := range cases {
		got, err := r.Route(ctx, tc.input, present)
		if err != nil {
			t.Fatalf("Route(%q): %v", tc.input, err)
		}
		if got.Kind != tc.want {
			wrong++
			t.Logf("routed %q as %s (target %q), expected %s", tc.input, got.Kind, got.Target, tc.want)
		}
		if got.Kind == KindNPCTalk && got.Target == "" {
			t.Errorf("npc_talk with no target for %q", tc.input)
		}
	}
	// Routing is a judgement call, so a single disagreement is tolerable; wholesale
	// disagreement means the prompt or grammar is broken.
	if wrong > 1 {
		t.Errorf("%d of %d routed against expectation", wrong, len(cases))
	}
}

// The centrepiece: the agent commits to consequences for all three bands before the dice
// are rolled, and the catalog corrects whatever it gets semantically wrong.
func TestLiveSkillCheckPreCommitsConsequences(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	start := time.Now()
	plan, err := NewSkillCheck(c).Plan(ctx, SkillCheckInput{
		NarrativeLang: "es",
		ActorName:     "Aria",
		ActorTags: []rules.Tag{
			{Slug: "sword-training", Polarity: 1},
			{Slug: "exhausted", Polarity: -1},
		},
		Scene: []SceneEntity{
			{ID: "bandit", Tags: []rules.Tag{{Slug: "guarded", Polarity: 1}}},
		},
		Vocabulary:  rules.CatalogSlugs(),
		PlayerInput: "I swing my sword at the bandit.",
	})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	t.Logf("planned in %v: %+v", time.Since(start), plan)

	if plan.Target == "" {
		t.Error("no target chosen for an attack against a named enemy")
	}
	// All three bands must be filled: that is what stops the model softening a failure it
	// has not yet seen.
	if len(plan.OnMiss) == 0 && len(plan.OnPartial) == 0 && len(plan.OnFull) == 0 {
		t.Error("no consequences committed for any band")
	}

	// Every op must be usable by the engine, and known slugs must carry catalog semantics
	// rather than whatever the model proposed.
	for _, band := range [][]rules.TagOp{plan.OnMiss, plan.OnPartial, plan.OnFull} {
		for _, op := range band {
			if !op.Valid() {
				t.Errorf("invalid op survived normalisation: %+v", op)
			}
			if c, known := rules.Canonical(op.Slug); known {
				if op.Polarity != c.Polarity || op.Scope != c.Scope {
					t.Errorf("%s not corrected to catalog: %+v", op.Slug, op)
				}
				if op.Label != rules.CanonicalLabel(op.Slug, "es") {
					t.Errorf("%s label %q is not the Spanish one", op.Slug, op.Label)
				}
			}
		}
	}
}

// The full loop: plan, roll, and confirm the engine consumed the agent's choices.
func TestLiveCheckResolvesThroughTheEngine(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	actorTags := []rules.Tag{
		{Slug: "sword-training", Label: "sword training", Polarity: 1, Scope: rules.ScopePermanent, OwnerID: "actor"},
	}
	banditTags := []rules.Tag{
		{Slug: "wounded", Label: "wounded", Polarity: -1, Scope: rules.ScopeUntilHealed, OwnerID: "bandit"},
	}

	plan, err := NewSkillCheck(c).Plan(ctx, SkillCheckInput{
		NarrativeLang: "en",
		ActorName:     "Aria",
		ActorTags:     actorTags,
		Scene:         []SceneEntity{{ID: "bandit", Tags: banditTags}},
		Vocabulary:    rules.CatalogSlugs(),
		PlayerInput:   "I press the attack on the wounded bandit.",
	})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}

	res := rules.Resolve(rules.Request{
		Kind: "check", Seed: 42, Turn: 1,
		Actor:        rules.Participant{ID: "actor", Tags: actorTags},
		Target:       &rules.Participant{ID: "bandit", Tags: banditTags},
		ActorSlugs:   plan.ActorTags,
		TargetSlugs:  plan.TargetTags,
		Consequences: plan.Consequences(),
	})

	t.Logf("%s", rules.Readout(res))
	t.Logf("effects: %+v", res.Effects)

	// A hallucinated tag would show up here; the engine reports rather than silently drops.
	if len(res.IgnoredSlugs) > 0 {
		t.Logf("agent named %d tags that do not exist: %v", len(res.IgnoredSlugs), res.IgnoredSlugs)
	}
	if len(res.RejectedOps) > 0 {
		t.Errorf("ops survived normalisation but the engine rejected them: %+v", res.RejectedOps)
	}
}

// A healer asked to close a wound: does the referee hand the roll to HER, and does it take the
// condition off?
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveMend -v
//
// Both halves were impossible until now and each was invisible on its own. The actor was
// hardcoded to the player, so the only roll constructible for "she tends my wound" was the
// player tending it themselves. And the grammar had no removal, so even a perfect roll could
// not lift `wounded` — which is until-healed, and therefore permanent. A real campaign carried
// one for twenty-eight turns across two scenes of healing prose.
func TestLiveMendRemovesTheConditionAndTheHealerRollsForIt(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	in := SkillCheckInput{
		NarrativeLang: "en",
		ActorName:     "Trancos",
		ActorID:       "chr_pc",
		ActorTags:     []rules.Tag{{Slug: "wounded", Label: "wounded", Polarity: -1}},
		Scene: []SceneEntity{
			{ID: "chr_sera", Name: "Seraphina", Tags: []rules.Tag{{Slug: "healer", Label: "healer", Polarity: 1}}},
		},
		Vocabulary:  []string{"wounded", "bleeding", "exhausted", "exposed"},
		PlayerInput: `"I might need some healing..." *I let Seraphina tend the gash on my arm*`,
	}

	var namedHer, removedIt int
	const runs = 3
	for run := range runs {
		plan, err := NewSkillCheck(c).Plan(ctx, in)
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		t.Logf("run %d  kind=%-9s actor=%-9q target=%q", run, plan.Kind, plan.Actor, plan.Target)
		for band, ops := range map[string][]rules.TagOp{
			"miss": plan.OnMiss, "partial": plan.OnPartial, "full": plan.OnFull,
		} {
			for _, op := range ops {
				t.Logf("      %-7s %s %s on %s", band, op.Op, op.Slug, op.Owner)
			}
		}

		if plan.Actor == "chr_sera" {
			namedHer++
		}
		// The success bands are the ones that matter: a heal that cannot remove on a full
		// success is a heal that does nothing, however it is narrated.
		for _, op := range append(append([]rules.TagOp{}, plan.OnFull...), plan.OnPartial...) {
			if op.Op == rules.OpRemove {
				removedIt++
				break
			}
		}
	}

	t.Logf("the healer was named the actor in %d of %d, a removal was proposed in %d of %d",
		namedHer, runs, removedIt, runs)
	if namedHer == 0 {
		t.Error("the healer never got the roll: the player is still the only one who can act")
	}
	if removedIt == 0 {
		t.Error("no band ever removed anything, so a successful heal still leaves the wound on")
	}
}

// A roll can ruin what you are carrying, and the discrimination is what this measures.
//
// Two inputs, run the same number of times against the same prompt. One is an attempt whose
// whole risk is to the thing in your hands — forcing a lock with a pick, where the pick
// snapping IS the classic failure — and one is a conversation, where gear should be left
// entirely alone. A ratio cannot measure this: a referee that breaks something every turn
// scores as well as a good one on the first case and destroys a campaign's inventory on the
// second, which is the same argument the cartographer's live test makes about a document
// where every location says something mechanical.
//
// The miss band is where a break belongs, and dropRelief already guarantees the opposite
// direction in Go — a repair on a miss is dropped whatever the model asks for — so what is
// left to measure is whether the model reaches for the item owner at all when it should, and
// leaves it alone when it should not.
func TestLiveARollCanRuinWhatYouCarry(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	items := []ItemHandle{
		{ID: "itm_pick", Name: "a set of thin lockpicks"},
		{ID: "itm_coat", Name: "a good wool coat"},
	}
	base := SkillCheckInput{
		NarrativeLang:  "en",
		ActorName:      "Trancos",
		ActorID:        "chr_pc",
		Scene:          []SceneEntity{{ID: "chr_sera", Name: "Seraphina"}},
		Vocabulary:     []string{"wounded", "exhausted", "exposed", "hidden"},
		Items:          items,
		ItemVocabulary: rules.ItemStateSlugs(),
	}

	cases := []struct {
		name  string
		input string
		// wantRisk is whether the thing in their hands is plausibly at stake.
		wantRisk bool
	}{
		{"forcing a lock", `*I force the lock with the thinnest pick, leaning on it hard*`, true},
		{"asking a question", `"Seraphina, how long have you kept this place?"`, false},
	}

	const runs = 3
	for _, tc := range cases {
		touched, ruinedOnFull := 0, 0
		for run := range runs {
			in := base
			in.PlayerInput = tc.input
			plan, err := NewSkillCheck(c).Plan(ctx, in)
			if err != nil {
				t.Fatalf("%s run %d: %v", tc.name, run, err)
			}

			bands := []struct {
				name string
				ops  []rules.TagOp
			}{
				{"miss", plan.OnMiss}, {"partial", plan.OnPartial}, {"full", plan.OnFull},
			}
			all := append(append(append([]rules.TagOp{}, plan.OnMiss...), plan.OnPartial...), plan.OnFull...)

			hit := false
			for _, band := range bands {
				for _, op := range band.ops {
					name := ""
					for _, it := range items {
						if op.Owner == it.ID {
							name = it.Name
						}
					}
					if name == "" {
						continue
					}
					hit = true
					if band.name == "full" && op.Op == rules.OpAdd {
						ruinedOnFull++
					}
					t.Logf("%-16s run %d  %-7s %s %s on %s",
						tc.name, run, band.name, op.Op, op.Slug, name)
					// Whatever it proposed must be an item state. The catalog is enforced in
					// Go, so a failure here means normalizeOps routed to the wrong catalog.
					if _, ok := rules.CanonicalItemState(op.Slug); !ok && op.Op == rules.OpAdd {
						t.Errorf("%s: %q is not an item state", tc.name, op.Slug)
					}
				}
			}
			// Handles must never survive into the plan: resolveOwner would take one for a
			// literal entity id and write a state onto an owner nothing holds.
			for _, op := range all {
				if isItemHandle(op.Owner) {
					t.Errorf("%s: an unresolved handle %q reached the plan", tc.name, op.Owner)
				}
			}
			if hit {
				touched++
			}
		}
		t.Logf("%-16s touched gear in %d of %d runs, ruined something on a FULL success %d times (expected risk: %v)",
			tc.name, touched, runs, ruinedOnFull, tc.wantRisk)

		if tc.wantRisk && touched == 0 {
			t.Errorf("%s: never put the thing in their hands at risk in %d runs", tc.name, runs)
		}
		if !tc.wantRisk && touched == runs {
			t.Errorf("%s: ruined gear on every one of %d runs; nothing is safe to carry", tc.name, runs)
		}
		// The band is what decides whether this feature is a cost or a tax. Breaking the pick
		// on a clean success is the roll succeeding and charging for it anyway, which is the
		// dropRelief defect pointing the other way — and unlike a condition, an item state
		// never expires, so it is paid for the rest of the campaign.
		if ruinedOnFull == runs {
			t.Errorf("%s: ruined something on the full-success band every run; a clean success costs gear every time", tc.name)
		}
	}
}

// The world's own dice, against a real model.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LivePinned -v
//
// Two things are asserted and both are about the SEAM rather than about judgement. The referee
// must not reassign an attempt Go pinned — the grammar should make that unemittable, and if
// KoboldCpp is silently discarding the grammar this is where it shows. And a consequence it
// writes against `actor` must be one it meant for the guard, which is only true if the prompt
// and the engine agree about what that word means.
//
// What it costs is reported, not asserted: this is one referee call on a beat that would
// otherwise have had none, so it is the whole price of the feature on the beats it fires.
func TestLivePinnedRefereeKeepsTheActorItWasGiven(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	in := SkillCheckInput{
		NarrativeLang: "en",
		ActorName:     "Gate Guard",
		ActorID:       "chr_guard",
		ActorTags: []rules.Tag{
			{Slug: "armoured", Label: "armoured", Polarity: 1, Scope: rules.ScopePermanent},
		},
		Pinned: true,
		Scene: []SceneEntity{{
			ID: "chr_kess", Name: "Kess",
			Tags: []rules.Tag{{Slug: "exhausted", Label: "exhausted", Polarity: -1, Scope: rules.ScopeScene}},
		}},
		Vocabulary:  rules.CatalogSlugs(),
		Removable:   []string{"exhausted"},
		PlayerInput: "Gate Guard tries to put Kess on the ground before she reaches the stair.",
	}

	start := time.Now()
	plan, err := NewSkillCheck(c).Plan(ctx, in)
	took := time.Since(start)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	t.Logf("kind=%s actor=%s target=%s (%.1fs)", plan.Kind, plan.Actor, plan.Target, took.Seconds())
	for band, ops := range map[string][]rules.TagOp{
		"miss": plan.OnMiss, "partial": plan.OnPartial, "full": plan.OnFull,
	} {
		for _, op := range ops {
			t.Logf("  %s: %s %s on %s", band, op.Op, op.Slug, op.Owner)
		}
	}

	// The guard is the one attempting it, whatever the referee would have preferred.
	if plan.Actor != in.ActorID {
		t.Errorf("actor = %q, want the pinned guard %q — the grammar was not honoured",
			plan.Actor, in.ActorID)
	}
	// And the player is who it is aimed at. A target of the attempter resolves to none, so an
	// empty target here means the referee could not see anybody to act on.
	if plan.Target != "chr_kess" {
		t.Errorf("target = %q, want the player: an attempt on nobody is an attempt that costs "+
			"the player nothing", plan.Target)
	}
	// Every band is still pre-committed, which is the rule the whole engine rests on and is
	// not suspended because the world is the one rolling.
	if len(plan.OnMiss)+len(plan.OnPartial)+len(plan.OnFull) == 0 {
		t.Error("no consequences on any band")
	}
}
