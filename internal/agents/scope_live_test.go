package agents

import (
	"context"
	"testing"
	"time"

	"ipg/internal/rules"
)

// The regression the trait/condition split exists to prevent: a permanent tag written as the
// consequence of a missed roll — a failed dice roll making a character permanently a coward.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveNoCheck -v
//
// The check is structural rather than hopeful: NormalizeOp only ever consults the CONDITION
// map, so a trait slug the model picked falls through to DefaultScope instead. Measured over
// four checks with both vocabularies deliberately offered: not one permanent consequence.
func TestLiveNoCheckEverWritesAPermanentTag(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	sc := NewSkillCheck(c)
	inputs := []string{
		"I swing my sword at the bandit.",
		"I try to talk the guard into letting me past.",
		"I run from the fight.",
		"I climb the wall in the dark.",
	}
	for _, input := range inputs {
		plan, err := sc.Plan(ctx, SkillCheckInput{
			NarrativeLang: "en", ActorName: "Trancos",
			ActorTags: []rules.Tag{{Slug: "sword-trained", Polarity: 1, Scope: rules.ScopePermanent}},
			Scene:     []SceneEntity{{ID: "chr_1", Name: "Bandit"}},
			// Deliberately offered BOTH vocabularies, which is what the split forbids in
			// production — if a permanent slug can leak through, this is how.
			Vocabulary:  append(rules.CatalogSlugs(), rules.TraitSlugs()...),
			PlayerInput: input,
		})
		if err != nil {
			t.Fatalf("%q: %v", input, err)
		}
		for band, ops := range map[string][]rules.TagOp{
			"miss": plan.OnMiss, "partial": plan.OnPartial, "full": plan.OnFull,
		} {
			for _, op := range ops {
				t.Logf("%-45q %-8s %s(%+d) %s", input, band, op.Slug, op.Polarity, op.Scope)
				if op.Scope == rules.ScopePermanent {
					t.Errorf("a %s consequence is PERMANENT: %s", band, op.Slug)
				}
			}
		}
	}
}
