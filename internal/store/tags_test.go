package store

import (
	"context"
	"errors"
	"testing"

	"ipg/internal/rules"
)

func tag(slug, label string, polarity int, scope rules.Scope, owner string, turn int) rules.Tag {
	return rules.Tag{
		Slug: slug, Label: label, Polarity: polarity,
		Scope: scope, OwnerID: owner, CreatedTurn: turn,
	}
}

func TestAddAndListTags(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	// Stats are permanent tags: this is the whole character sheet.
	traits := []rules.Tag{
		tag("graceful", "grácil", 1, rules.ScopePermanent, pc.ID, 0),
		tag("sword-training", "adiestramiento con espada", 1, rules.ScopePermanent, pc.ID, 0),
		tag("frail", "frágil", -1, rules.ScopePermanent, pc.ID, 0),
	}
	for _, tr := range traits {
		if _, err := s.AddTag(ctx, c.ID, tr); err != nil {
			t.Fatalf("AddTag(%s): %v", tr.Slug, err)
		}
	}

	got, err := s.ActiveTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d tags", len(got))
	}
	// Slug is the mechanics key; label is localized display text. Both must survive.
	for _, g := range got {
		if g.Slug == "graceful" && g.Label != "grácil" {
			t.Errorf("label lost: %+v", g)
		}
		if g.Scope != rules.ScopePermanent {
			t.Errorf("scope lost: %+v", g)
		}
	}
}

func TestAddTagNormalisesAndDefaultsLabel(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	got, err := s.AddTag(ctx, c.ID, tag("  Sword Training!  ", "", 1, rules.ScopePermanent, pc.ID, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got.Slug != "sword-training" {
		t.Errorf("slug %q not normalised", got.Slug)
	}
	if got.Label != "sword-training" {
		t.Errorf("label %q — should fall back to the slug", got.Label)
	}
}

// The agent will routinely propose wounded on an already-wounded target. With flat ±1
// weights a second copy would be wrong, so this is a no-op rather than an error.
func TestAddingAnActiveTagTwiceIsANoOp(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	first, err := s.AddTag(ctx, c.ID, tag("wounded", "herido", -1, rules.ScopeUntilHealed, pc.ID, 3))
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.AddTag(ctx, c.ID, tag("wounded", "herido", -1, rules.ScopeUntilHealed, pc.ID, 7))
	if err != nil {
		t.Fatalf("re-adding should not error: %v", err)
	}
	if second.CreatedTurn != first.CreatedTurn {
		t.Errorf("re-add replaced the original (turn %d -> %d)", first.CreatedTurn, second.CreatedTurn)
	}

	got, _ := s.ActiveTags(ctx, c.ID, pc.ID)
	if len(got) != 1 {
		t.Fatalf("wounded stacked: %d copies", len(got))
	}
}

func TestInvalidTagsRejected(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	bad := map[string]rules.Tag{
		"zero polarity": tag("x", "x", 0, rules.ScopeScene, pc.ID, 0),
		"polarity 2":    tag("x", "x", 2, rules.ScopeScene, pc.ID, 0),
		"bad scope":     tag("x", "x", 1, rules.Scope("forever"), pc.ID, 0),
		"empty slug":    tag("!!!", "x", 1, rules.ScopeScene, pc.ID, 0),
		"no owner":      tag("x", "x", 1, rules.ScopeScene, "", 0),
	}
	for name, tg := range bad {
		if _, err := s.AddTag(ctx, c.ID, tg); err == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}
}

// Removal retires the row rather than deleting it, so the history of what was applied and
// when survives for the chronicler and for debugging.
func TestRemoveTagRetiresRatherThanDeletes(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	if _, err := s.AddTag(ctx, c.ID, tag("wounded", "herido", -1, rules.ScopeUntilHealed, pc.ID, 2)); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveTag(ctx, c.ID, pc.ID, "Wounded", 9); err != nil {
		t.Fatalf("RemoveTag should normalise the slug: %v", err)
	}

	active, _ := s.ActiveTags(ctx, c.ID, pc.ID)
	if len(active) != 0 {
		t.Fatalf("tag still active: %+v", active)
	}

	var n, removedTurn int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(MAX(removed_turn), 0) FROM tags WHERE campaign_id = ?`,
		c.ID).Scan(&n, &removedTurn); err != nil {
		t.Fatal(err)
	}
	if n != 1 || removedTurn != 9 {
		t.Errorf("history lost: %d rows, removed_turn %d", n, removedTurn)
	}

	if err := s.RemoveTag(ctx, c.ID, pc.ID, "wounded", 10); !errors.Is(err, ErrNotFound) {
		t.Errorf("removing an already-retired tag: %v", err)
	}

	// The slug can recur once retired: you can be wounded again later.
	if _, err := s.AddTag(ctx, c.ID, tag("wounded", "herido", -1, rules.ScopeUntilHealed, pc.ID, 12)); err != nil {
		t.Fatalf("re-wounding after healing: %v", err)
	}
}

// The engine decides what expires; the store only persists that decision.
func TestExpireBoundaryClearsOnlyScopedTags(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	for _, tg := range []rules.Tag{
		tag("off-balance", "desequilibrado", -1, rules.ScopeExchange, pc.ID, 1),
		tag("exposed", "expuesto", -1, rules.ScopeScene, pc.ID, 1),
		tag("wounded", "herido", -1, rules.ScopeUntilHealed, pc.ID, 1),
		tag("sword-training", "espada", 1, rules.ScopePermanent, pc.ID, 0),
	} {
		if _, err := s.AddTag(ctx, c.ID, tg); err != nil {
			t.Fatal(err)
		}
	}

	cleared, err := s.ExpireBoundary(ctx, c.ID, rules.BoundaryExchange, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared) != 1 || cleared[0].Slug != "off-balance" {
		t.Fatalf("exchange boundary cleared %+v", cleared)
	}

	cleared, err = s.ExpireBoundary(ctx, c.ID, rules.BoundaryScene, 6)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared) != 1 || cleared[0].Slug != "exposed" {
		t.Fatalf("scene boundary cleared %+v", cleared)
	}

	// A wound must outlive the scene it was taken in.
	active, _ := s.ActiveTags(ctx, c.ID, pc.ID)
	if len(active) != 2 {
		t.Fatalf("expected wounded and sword-training to survive, got %+v", active)
	}

	if cleared, err := s.ExpireBoundary(ctx, c.ID, rules.BoundaryScene, 7); err != nil || cleared != nil {
		t.Errorf("expiring with nothing to clear: %+v %v", cleared, err)
	}
}

// The vocabulary is what stops an agent coining "hurt" when "wounded" already exists, so
// it must include retired slugs too.
func TestTagVocabularyIncludesRetiredSlugs(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	if _, err := s.AddTag(ctx, c.ID, tag("wounded", "herido", -1, rules.ScopeUntilHealed, pc.ID, 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTag(ctx, c.ID, tag("exposed", "expuesto", -1, rules.ScopeScene, pc.ID, 1)); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveTag(ctx, c.ID, pc.ID, "wounded", 4); err != nil {
		t.Fatal(err)
	}

	vocab, err := s.TagVocabulary(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(vocab) != 2 || vocab[0] != "exposed" || vocab[1] != "wounded" {
		t.Fatalf("vocabulary %v — a healed wound must still be known", vocab)
	}
}

// The engine's Effects must land atomically; a turn cannot be half-applied.
func TestApplyEffects(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	if _, err := s.AddTag(ctx, c.ID, tag("guarded", "en guardia", 1, rules.ScopeScene, "bandit-1", 1)); err != nil {
		t.Fatal(err)
	}

	err := s.ApplyEffects(ctx, c.ID, []rules.Effect{
		{
			Op: rules.OpAdd, OwnerID: "bandit-1", Slug: "wounded",
			Tag: tag("wounded", "herido", -1, rules.ScopeUntilHealed, "bandit-1", 4),
		},
		{
			Op: rules.OpAdd, OwnerID: pc.ID, Slug: "off-balance",
			Tag: tag("off-balance", "desequilibrado", -1, rules.ScopeExchange, pc.ID, 4),
		},
		{
			Op: rules.OpRemove, OwnerID: "bandit-1", Slug: "guarded",
			Tag: rules.Tag{CreatedTurn: 4},
		},
	})
	if err != nil {
		t.Fatalf("ApplyEffects: %v", err)
	}

	bandit, _ := s.ActiveTags(ctx, c.ID, "bandit-1")
	if len(bandit) != 1 || bandit[0].Slug != "wounded" {
		t.Fatalf("bandit tags %+v", bandit)
	}
	player, _ := s.ActiveTags(ctx, c.ID, pc.ID)
	if len(player) != 1 || player[0].Slug != "off-balance" {
		t.Fatalf("player tags %+v", player)
	}
}

func TestApplyEffectsIsIdempotentForAdds(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	effect := rules.Effect{
		Op: rules.OpAdd, OwnerID: "bandit-1", Slug: "wounded",
		Tag: tag("wounded", "herido", -1, rules.ScopeUntilHealed, "bandit-1", 4),
	}
	for i := 0; i < 3; i++ {
		if err := s.ApplyEffects(ctx, c.ID, []rules.Effect{effect}); err != nil {
			t.Fatalf("pass %d: %v", i, err)
		}
	}
	got, _ := s.ActiveTags(ctx, c.ID, "bandit-1")
	if len(got) != 1 {
		t.Fatalf("wounded applied %d times", len(got))
	}
}

// Tags belong to a campaign: one playthrough must never see another's state.
func TestTagsAreScopedToTheirCampaign(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	a, _ := newCampaign(t, s)
	b, _, err := s.CreateCampaign(ctx, NewCampaign{Name: "Other", CharacterName: "Someone"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.AddTag(ctx, a.ID, tag("wounded", "herido", -1, rules.ScopeUntilHealed, "shared-id", 1)); err != nil {
		t.Fatal(err)
	}
	got, err := s.ActiveTags(ctx, b.ID, "shared-id")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("campaign B saw campaign A's tags: %+v", got)
	}
}
