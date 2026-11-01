package rules

import (
	"fmt"
	"slices"
	"testing"
)

// The whole point of Preview is that it cannot lie about the roll it previews, so these tests
// assert AGREEMENT rather than any particular arithmetic — the numbers themselves are already
// pinned by resolve_test.go, and asserting them twice here would only mean two places to edit
// when a modifier changes.
//
// A preview that drifts from its roll is worse than no preview: the player is shown the
// modifiers, commits to the check on the strength of them, and the dice then use a different
// net. That failure is silent by construction, which is why it gets a test of its own.

// previewCases covers every source of a modifier: the actor's tags, the target's inverted, a
// mend's exemption from that inversion, standing, disposition, a room condition, an authored
// rider, and the closeness rider.
func previewCases(t *testing.T) map[string]Request {
	t.Helper()
	cases := map[string]Request{}

	bare := fight()
	cases["no modifiers at all"] = bare

	actor := fight()
	actor.ActorSlugs = []string{"sword-training", "flanking", "exhausted"}
	cases["actor tags at face value"] = actor

	inverted := fight()
	inverted.ActorSlugs = []string{"sword-training"}
	inverted.TargetSlugs = []string{"wounded", "armoured"}
	cases["target tags inverted"] = inverted

	mend := fight()
	mend.Kind = KindMend
	mend.TargetSlugs = []string{"wounded", "armoured"}
	cases["a mend does not invert"] = mend

	feelings := fight()
	feelings.Standing = 2
	feelings.Disposition = -3
	cases["standing and disposition"] = feelings

	// A slug the referee named that nobody is carrying. Reported, not silently dropped.
	ignored := fight()
	ignored.ActorSlugs = []string{"sword-training", "nonexistent-slug"}
	ignored.TargetSlugs = []string{"also-not-real"}
	cases["ignored slugs"] = ignored

	room := fight()
	room.PlaceID = "place-1"
	room.Rules = PlaceRiders([]Tag{
		{Slug: "pitch-dark", Label: "pitch dark", Polarity: -1, Scope: ScopeCampaign, OwnerID: "place-1"},
	})
	cases["a room condition"] = room

	bond := fight()
	bond.Kind = KindSeduce
	bond.Rules = BondRiders(3)
	cases["the closeness rider"] = bond

	everything := fight()
	everything.ActorSlugs = []string{"sword-training", "exhausted"}
	everything.TargetSlugs = []string{"wounded"}
	everything.Standing = 1
	everything.Disposition = 2
	everything.PlaceID = "place-1"
	everything.Rules = append(
		PlaceRiders([]Tag{
			{Slug: "pitch-dark", Label: "pitch dark", Polarity: -1, Scope: ScopeCampaign, OwnerID: "place-1"},
		}),
		BondRiders(2)...,
	)
	cases["all of it at once"] = everything

	return cases
}

// The load-bearing assertion of the whole milestone.
func TestPreviewAgreesWithResolve(t *testing.T) {
	for name, req := range previewCases(t) {
		t.Run(name, func(t *testing.T) {
			p := PreviewRoll(req)
			res := Resolve(req)

			if p.Net != res.Outcome.Net {
				t.Errorf("net: preview %d, roll %d", p.Net, res.Outcome.Net)
			}
			if !slices.Equal(modifierKeys(p.Modifiers), modifierKeys(res.Modifiers)) {
				t.Errorf("modifiers differ:\n preview %v\n roll    %v",
					modifierKeys(p.Modifiers), modifierKeys(res.Modifiers))
			}
			if !slices.Equal(p.IgnoredSlugs, res.IgnoredSlugs) {
				t.Errorf("ignored slugs: preview %v, roll %v", p.IgnoredSlugs, res.IgnoredSlugs)
			}
			if !slices.Equal(p.FiredRules, res.FiredRules) {
				t.Errorf("fired rules: preview %v, roll %v", p.FiredRules, res.FiredRules)
			}
			// Agreement between two empty lists is agreement about nothing. Every case but the
			// bare one exists to put a modifier in play, so a case that produced none is a
			// broken fixture reporting a pass.
			if name != "no modifiers at all" && len(p.Modifiers) == 0 {
				t.Errorf("fixture produced no modifiers, so this case asserts nothing")
			}
		})
	}
}

// The thresholds travel with the preview so the screen does not hardcode them, and they must
// be the ones the roll is actually banded against.
func TestPreviewCarriesTheBandThresholds(t *testing.T) {
	p := PreviewRoll(fight())
	if BandFor(p.PartialFrom) != Partial {
		t.Errorf("PartialFrom %d does not band as PARTIAL", p.PartialFrom)
	}
	if BandFor(p.PartialFrom-1) != Miss {
		t.Errorf("one under PartialFrom (%d) should be a MISS", p.PartialFrom-1)
	}
	if BandFor(p.FullFrom) != Full {
		t.Errorf("FullFrom %d does not band as FULL", p.FullFrom)
	}
	if BandFor(p.FullFrom-1) != Partial {
		t.Errorf("one under FullFrom (%d) should be a PARTIAL", p.FullFrom-1)
	}
}

// A preview is not a roll, so it must not depend on (seed, turn) at all. This is what lets the
// panel be re-rendered on every PlayView read, and on a restart, without anything shifting —
// and it is the other half of pending_checks persisting at_turn: the preview is stable across
// the wait because it never looked at the turn, and the DICE are stable because at_turn is
// written down.
func TestPreviewIgnoresSeedAndTurn(t *testing.T) {
	base := fight()
	base.ActorSlugs = []string{"sword-training", "exhausted"}
	base.TargetSlugs = []string{"wounded"}
	want := PreviewRoll(base)

	for _, shift := range []struct {
		seed uint64
		turn int
	}{
		{base.Seed, base.Turn + 1}, {base.Seed, base.Turn + 97}, {base.Seed + 1, base.Turn},
		{0, 0}, {^uint64(0), 1 << 20},
	} {
		req := base
		req.Seed, req.Turn = shift.seed, shift.turn
		got := PreviewRoll(req)
		if got.Net != want.Net || !slices.Equal(modifierKeys(got.Modifiers), modifierKeys(want.Modifiers)) {
			t.Fatalf("preview moved with (seed=%d, turn=%d): net %d vs %d",
				shift.seed, shift.turn, got.Net, want.Net)
		}
	}
}

// Previewing must not consume or advance anything — the panel may be built many times over
// while the player thinks about it.
func TestPreviewIsRepeatable(t *testing.T) {
	req := fight()
	req.ActorSlugs = []string{"sword-training"}
	req.TargetSlugs = []string{"wounded"}
	first := PreviewRoll(req)
	for i := 0; i < 5; i++ {
		again := PreviewRoll(req)
		if again.Net != first.Net || !slices.Equal(modifierKeys(again.Modifiers), modifierKeys(first.Modifiers)) {
			t.Fatalf("preview %d differs from the first", i+1)
		}
	}
}

// modifierKeys renders a modifier list as comparable strings, so a difference in source, slug,
// value or ORDER is reported rather than passing as "same length".
func modifierKeys(mods []Modifier) []string {
	out := make([]string, 0, len(mods))
	for _, m := range mods {
		out = append(out, fmt.Sprintf("%s/%s=%+d", m.Source, m.Slug, m.Value))
	}
	return out
}
