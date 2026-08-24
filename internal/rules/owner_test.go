package rules

import (
	"strings"
	"testing"
)

// Consequences can land on the actor, the target, the room itself, or a named bystander.
// The room case is how "the lamp goes out" attaches to somewhere durable.
func TestOwnerResolution(t *testing.T) {
	cases := []struct {
		owner string
		want  string
	}{
		{OwnerActor, "pc"},
		{OwnerTarget, "bandit-1"},
		// The ROOM's id, not the literal word. It resolved to "scene" for every milestone up
		// to this one, which is not an id anything holds — so an op that named the scene wrote
		// a tag onto an owner no read ever looked at.
		{OwnerScene, "plc_cellar"},
		{"innkeeper", "innkeeper"}, // a literal id: a bystander caught in the action
	}

	for _, c := range cases {
		req := fight()
		req.PlaceID = "plc_cellar"
		req.Consequences = Consequences{
			OnMiss:    []TagOp{{Op: OpAdd, Owner: c.owner, Slug: "shaken", Polarity: -1, Scope: ScopeScene}},
			OnPartial: []TagOp{{Op: OpAdd, Owner: c.owner, Slug: "shaken", Polarity: -1, Scope: ScopeScene}},
			OnFull:    []TagOp{{Op: OpAdd, Owner: c.owner, Slug: "shaken", Polarity: -1, Scope: ScopeScene}},
		}
		res := Resolve(req)
		if len(res.Effects) != 1 {
			t.Fatalf("owner %q: got %d effects", c.owner, len(res.Effects))
		}
		if got := res.Effects[0].OwnerID; got != c.want {
			t.Errorf("owner %q resolved to %q, want %q", c.owner, got, c.want)
		}
		if got := res.Effects[0].Tag.OwnerID; got != c.want {
			t.Errorf("owner %q: created tag carries %q", c.owner, got)
		}
	}
}

// A room needs a row before anything can be written onto it. A scene set nowhere named has
// none, so an op aimed at the room is rejected exactly as one aimed at an absent target is —
// rather than landing on an owner called "" that every read would then have to know about.
func TestSceneOwnerNeedsAPlace(t *testing.T) {
	req := fight()
	req.PlaceID = ""
	op := TagOp{Op: OpAdd, Owner: OwnerScene, Slug: "on-fire", Polarity: -1, Scope: ScopeScene}
	req.Consequences = Consequences{OnMiss: []TagOp{op}, OnPartial: []TagOp{op}, OnFull: []TagOp{op}}

	res := Resolve(req)
	if len(res.Effects) != 0 {
		t.Fatalf("got %d effects with no place, want 0", len(res.Effects))
	}
	if len(res.RejectedOps) != 1 {
		t.Fatalf("got %d rejected ops, want 1", len(res.RejectedOps))
	}
}

// Removal carries no tag, only the slug to retire.
func TestRemoveOpProducesNoTag(t *testing.T) {
	req := fight()
	op := TagOp{Op: OpRemove, Owner: OwnerTarget, Slug: "Wounded"}
	req.Consequences = Consequences{OnMiss: []TagOp{op}, OnPartial: []TagOp{op}, OnFull: []TagOp{op}}

	res := Resolve(req)
	if len(res.Effects) != 1 {
		t.Fatalf("got %d effects", len(res.Effects))
	}
	e := res.Effects[0]
	if e.Op != OpRemove {
		t.Errorf("op %q", e.Op)
	}
	if e.Slug != "wounded" {
		t.Errorf("slug %q — should have been normalised", e.Slug)
	}
	if e.Tag.Slug != "" {
		t.Errorf("removal should not carry a tag, got %+v", e.Tag)
	}
}

// An add with no label falls back to the slug: a slug on screen beats a blank chip.
func TestMissingLabelFallsBackToSlug(t *testing.T) {
	req := fight()
	op := TagOp{Op: OpAdd, Owner: OwnerActor, Slug: "Off Balance", Polarity: -1, Scope: ScopeExchange}
	req.Consequences = Consequences{OnMiss: []TagOp{op}, OnPartial: []TagOp{op}, OnFull: []TagOp{op}}

	res := Resolve(req)
	if got := res.Effects[0].Tag.Label; got != "off-balance" {
		t.Errorf("label %q, want the normalised slug", got)
	}
}

func TestBandString(t *testing.T) {
	for band, want := range map[Band]string{
		Miss: "MISS", Partial: "PARTIAL", Full: "FULL", Band(99): "UNKNOWN",
	} {
		if got := band.String(); got != want {
			t.Errorf("Band(%d).String() = %q, want %q", band, got, want)
		}
	}
}

func TestConsequencesForUnknownBandIsEmpty(t *testing.T) {
	c := Consequences{OnMiss: []TagOp{{Slug: "x"}}}
	if got := c.For(Band(99)); got != nil {
		t.Errorf("unknown band returned %+v", got)
	}
	if got := (Rider{OnMiss: []TagOp{{Slug: "x"}}}).For(Band(99)); got != nil {
		t.Errorf("rider unknown band returned %+v", got)
	}
}

// A modifier worth more than one point must show its magnitude, or the arithmetic in the
// readout will not add up for the player.
func TestReadoutShowsMultiPointModifiers(t *testing.T) {
	req := fight()
	req.Standing = -2

	got := Readout(Resolve(req))
	if !strings.Contains(got, "-standing(2)") {
		t.Errorf("readout %q should show the magnitude of a 2-point modifier", got)
	}

	req.Standing = -1
	if got := Readout(Resolve(req)); !strings.Contains(got, "-standing") || strings.Contains(got, "(1)") {
		t.Errorf("readout %q should omit the magnitude for a 1-point modifier", got)
	}
}

func TestReadoutWithNoModifiers(t *testing.T) {
	req := fight()
	got := Readout(Resolve(req))
	if !strings.Contains(got, "2d6=") || !strings.Contains(got, "->") {
		t.Errorf("bare readout malformed: %q", got)
	}
}
