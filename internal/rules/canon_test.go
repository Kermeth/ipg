package rules

import "testing"

// The plan's worked example: authoring "Magic is chaotic" with a rider must make every magic
// check deterministically harder and produce a wild surge on a miss — enforced by Go, whether
// or not the model remembers the rule exists.
func chaoticMagic() WorldRule {
	return WorldRule{
		ID:     "rule-magic-chaotic",
		Active: true,
		Rider: &Rider{
			When:  Predicate{AnyTag: []string{"magic"}},
			Apply: []Tag{{Slug: "chaotic-magic", Label: "chaotic magic", Polarity: -1}},
			OnMiss: []TagOp{{
				Op: OpAdd, Owner: OwnerActor, Slug: "wild-surge", Label: "wild surge",
				Polarity: -1, Scope: ScopeScene,
			}},
		},
	}
}

func caster() Request {
	return Request{
		Kind: "cast",
		Seed: 77,
		Turn: 1,
		Actor: Participant{
			ID: "pc",
			Tags: []Tag{
				{Slug: "magic", Label: "magic", Polarity: 1, Scope: ScopePermanent, OwnerID: "pc"},
				{Slug: "focused", Label: "focused", Polarity: 1, Scope: ScopeScene, OwnerID: "pc"},
			},
		},
		ActorSlugs: []string{"magic"},
		Rules:      []WorldRule{chaoticMagic()},
	}
}

func TestRiderPenalisesEveryMatchingCheck(t *testing.T) {
	res := Resolve(caster())

	// magic(+1) from the actor, chaotic-magic(-1) from canon.
	if res.Outcome.Net != 0 {
		t.Fatalf("net %d, want 0\n%s", res.Outcome.Net, Readout(res))
	}
	if len(res.FiredRules) != 1 || res.FiredRules[0] != "rule-magic-chaotic" {
		t.Fatalf("fired = %v", res.FiredRules)
	}

	var found bool
	for _, m := range res.Modifiers {
		if m.Source == SourceRider && m.Slug == "chaotic-magic" && m.Value == -1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("rider modifier absent: %+v", res.Modifiers)
	}
}

func TestRiderDoesNotFireOnUnrelatedActions(t *testing.T) {
	req := caster()
	req.Kind = "attack"
	req.Actor.Tags = append(req.Actor.Tags,
		Tag{Slug: "sword-training", Label: "sword training", Polarity: 1, Scope: ScopePermanent, OwnerID: "pc"})
	req.ActorSlugs = []string{"sword-training"} // no magic tag in play

	res := Resolve(req)
	if len(res.FiredRules) != 0 {
		t.Fatalf("rider fired on a sword swing: %v", res.FiredRules)
	}
	if res.Outcome.Net != 1 {
		t.Fatalf("net %d, want 1", res.Outcome.Net)
	}
}

func TestInactiveRuleNeverFires(t *testing.T) {
	req := caster()
	req.Rules[0].Active = false

	res := Resolve(req)
	if len(res.FiredRules) != 0 {
		t.Fatalf("an inactive rule fired: %v", res.FiredRules)
	}
	if res.Outcome.Net != 1 {
		t.Fatalf("net %d, want 1 — only the actor's magic tag should count", res.Outcome.Net)
	}
}

func TestRuleWithoutRiderIsPureFlavour(t *testing.T) {
	req := caster()
	req.Rules = []WorldRule{{ID: "rule-apocalypse", Active: true}} // no rider

	res := Resolve(req)
	if len(res.FiredRules) != 0 || len(res.Modifiers) != 1 {
		t.Fatalf("a rider-less rule affected the roll: fired=%v mods=%+v",
			res.FiredRules, res.Modifiers)
	}
}

// The wild surge must appear on a miss and only on a miss.
func TestRiderConsequenceFiresOnlyOnItsBand(t *testing.T) {
	req := caster()

	sawMiss, sawOther := false, false
	for turn := 0; turn < 300 && !(sawMiss && sawOther); turn++ {
		r := req
		r.Turn = turn
		res := Resolve(r)

		surge := false
		for _, e := range res.Effects {
			if e.Slug == "wild-surge" {
				surge = true
				if e.Source != "rule-magic-chaotic" {
					t.Errorf("surge attributed to %q, not the rule", e.Source)
				}
				if e.OwnerID != "pc" {
					t.Errorf("surge landed on %q, not the caster", e.OwnerID)
				}
			}
		}

		if res.Outcome.Band == Miss {
			sawMiss = true
			if !surge {
				t.Fatalf("turn %d missed but produced no wild surge", turn)
			}
		} else {
			sawOther = true
			if surge {
				t.Fatalf("turn %d banded %v yet surged", turn, res.Outcome.Band)
			}
		}
	}
	if !sawMiss || !sawOther {
		t.Fatal("did not observe both a miss and a non-miss")
	}
}

// Riders see only the participants' applied tags, never modifiers another rider added.
// Without that, riders would cascade and the result would depend on rule ordering.
func TestRidersDoNotCascade(t *testing.T) {
	first := chaoticMagic()
	second := WorldRule{
		ID:     "rule-feeds-on-chaos",
		Active: true,
		Rider: &Rider{
			// Keys off the tag the first rider applies. It must NOT fire.
			When:  Predicate{AnyTag: []string{"chaotic-magic"}},
			Apply: []Tag{{Slug: "cascade", Label: "cascade", Polarity: -1}},
		},
	}

	req := caster()
	req.Rules = []WorldRule{first, second}
	res := Resolve(req)

	for _, id := range res.FiredRules {
		if id == "rule-feeds-on-chaos" {
			t.Fatalf("riders cascaded: %v\n%s", res.FiredRules, Readout(res))
		}
	}

	// Order must not matter either.
	req.Rules = []WorldRule{second, first}
	if reversed := Resolve(req); reversed.Outcome.Net != res.Outcome.Net {
		t.Fatalf("rule order changed the result: %d vs %d", res.Outcome.Net, reversed.Outcome.Net)
	}
}

// Canon consequences are added alongside the agent's, not instead of them.
func TestAgentAndRiderConsequencesCoexist(t *testing.T) {
	req := caster()
	req.Consequences = Consequences{
		OnMiss: []TagOp{{Op: OpAdd, Owner: OwnerActor, Slug: "drained", Label: "agotado",
			Polarity: -1, Scope: ScopeScene}},
	}

	for turn := 0; turn < 300; turn++ {
		r := req
		r.Turn = turn
		res := Resolve(r)
		if res.Outcome.Band != Miss {
			continue
		}
		got := map[string]string{}
		for _, e := range res.Effects {
			got[e.Slug] = e.Source
		}
		if got["drained"] != SourceAgent {
			t.Fatalf("agent consequence missing or misattributed: %v", got)
		}
		if got["wild-surge"] != "rule-magic-chaotic" {
			t.Fatalf("rider consequence missing or misattributed: %v", got)
		}
		return
	}
	t.Fatal("never rolled a miss")
}

// A rider with Always fires on every check, which is how a world-wide premise
// ("the world is dying") is expressed.
func TestAlwaysRiderAppliesEverywhere(t *testing.T) {
	req := caster()
	req.Rules = append(req.Rules, WorldRule{
		ID: "rule-dying-world", Active: true,
		Rider: &Rider{
			When:  Predicate{Always: true},
			Apply: []Tag{{Slug: "dying-world", Label: "dying world", Polarity: -1}},
		},
	})

	res := Resolve(req)
	if len(res.FiredRules) != 2 {
		t.Fatalf("fired %v, want both rules", res.FiredRules)
	}
	if res.Outcome.Net != -1 { // magic(+1) chaotic(-1) dying(-1)
		t.Fatalf("net %d, want -1\n%s", res.Outcome.Net, Readout(res))
	}
}
