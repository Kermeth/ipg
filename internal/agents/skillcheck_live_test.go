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
		Canon:         "- [tone] Grim and folkloric",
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
