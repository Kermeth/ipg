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

// The referee's vocabulary is CONDITIONS, and all four catalogs are written into this one
// table — so separating them is the query's whole job. A place's conditions are rows owned by
// the room and an item's states are rows owned by the thing, which the join removes; a
// character's traits are rows owned by the character exactly as their conditions are, which
// only the scope can tell apart.
func TestTagVocabularyIsConditionsOnly(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	npc, err := s.CreateNPC(ctx, c.ID, "Sera", "A ledger clerk.", "")
	if err != nil {
		t.Fatal(err)
	}

	// What must survive: a condition on the player, and one on somebody else.
	if _, err := s.AddTag(ctx, c.ID, tag("wounded", "herido", -1, rules.ScopeUntilHealed, pc.ID, 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTag(ctx, c.ID, tag("rattled", "alterado", -1, rules.ScopeScene, npc.ID, 1)); err != nil {
		t.Fatal(err)
	}

	// What must not: a trait, a room's condition, a thing's state, and a row whose owner is
	// gone. Each is a slug the referee would otherwise be invited to put on a person.
	if _, err := s.AddTag(ctx, c.ID, tag("cowardly", "cobarde", -1, rules.ScopePermanent, pc.ID, 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTag(ctx, c.ID, tag("pitch-dark", "oscuridad total", -1, rules.ScopeCampaign, "plc_deadbeef", 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTag(ctx, c.ID, tag("rusted", "oxidado", -1, rules.ScopeCampaign, "itm_deadbeef", 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTag(ctx, c.ID, tag("orphaned", "huérfano", -1, rules.ScopeScene, "chr_deadbeef", 1)); err != nil {
		t.Fatal(err)
	}

	vocab, err := s.TagVocabulary(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(vocab) != 2 || vocab[0] != "rattled" || vocab[1] != "wounded" {
		t.Fatalf("vocabulary %v — want exactly the two conditions on real characters", vocab)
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

	_, err := s.ApplyEffects(ctx, c.ID, []rules.Effect{
		{
			Op: rules.OpAdd, OwnerID: "bandit-1", Slug: "wounded",
			Tag: tag("wounded", "herido", -1, rules.ScopeUntilHealed, "bandit-1", 4),
		},
		{
			Op: rules.OpAdd, OwnerID: pc.ID, Slug: "off-balance",
			Tag: tag("off-balance", "desequilibrado", -1, rules.ScopeExchange, pc.ID, 4),
		},
		{Op: rules.OpRemove, OwnerID: "bandit-1", Slug: "guarded"},
	}, 4)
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
	for i := range 3 {
		landed, err := s.ApplyEffects(ctx, c.ID, []rules.Effect{effect}, 4)
		if err != nil {
			t.Fatalf("pass %d: %v", i, err)
		}
		// The first pass changes the world; the two after it change nothing, and saying so is
		// what stops a caller reporting a wound that did not happen. A referee answering
		// `wounded` for somebody already wounded proposes exactly this, and the Narrator handed
		// it writes a fresh injury for a state that never moved.
		if want := 1; i == 0 && len(landed) != want {
			t.Errorf("the first pass reported %d effects, want %d", len(landed), want)
		}
		if i > 0 && len(landed) != 0 {
			t.Errorf("pass %d reported %d effects for a no-op", i, len(landed))
		}
	}
	got, _ := s.ActiveTags(ctx, c.ID, "bandit-1")
	if len(got) != 1 {
		t.Fatalf("wounded applied %d times", len(got))
	}
}

// The mirror of the above for removals: retiring a tag nobody has changes nothing and must be
// reported as nothing.
func TestApplyEffectsReportsOnlyWhatChanged(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	landed, err := s.ApplyEffects(ctx, c.ID, []rules.Effect{
		{Op: rules.OpRemove, OwnerID: "bandit-1", Slug: "wounded"},
	}, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(landed) != 0 {
		t.Errorf("removing a tag nobody had reported %d effects", len(landed))
	}

	if _, err := s.ApplyEffects(ctx, c.ID, []rules.Effect{{
		Op: rules.OpAdd, OwnerID: "bandit-1", Slug: "wounded",
		Tag: tag("wounded", "herido", -1, rules.ScopeUntilHealed, "bandit-1", 4),
	}}, 4); err != nil {
		t.Fatal(err)
	}
	landed, err = s.ApplyEffects(ctx, c.ID, []rules.Effect{
		{Op: rules.OpRemove, OwnerID: "bandit-1", Slug: "wounded"},
	}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(landed) != 1 {
		t.Errorf("a real healing reported %d effects, want 1", len(landed))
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

// An exchange tag is a momentary advantage and must last exactly one exchange: usable on the
// next check, gone after it. Nothing ever ended an exchange — ExpireBoundary was only called
// with BoundaryScene — so `exchange` behaved identically to `scene` and a flanking bonus
// earned three turns earlier was still being added to the roll.
func TestExchangeTagsLastExactlyOneExchange(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	// Turn 5 earns it.
	if _, err := s.AddTag(ctx, c.ID, rules.Tag{
		Slug: "flanking", Label: "flanking", Polarity: 1,
		Scope: rules.ScopeExchange, OwnerID: pc.ID, CreatedTurn: 5,
	}); err != nil {
		t.Fatal(err)
	}
	// A scene tag alongside it, which must NOT be swept up by an exchange ending.
	if _, err := s.AddTag(ctx, c.ID, rules.Tag{
		Slug: "cornered", Label: "cornered", Polarity: -1,
		Scope: rules.ScopeScene, OwnerID: pc.ID, CreatedTurn: 5,
	}); err != nil {
		t.Fatal(err)
	}

	// The check on turn 5 itself must leave it alone, or a tag would be retired in the same
	// instant it was created and could never affect anything at all.
	if _, err := s.ExpireExchange(ctx, c.ID, 5); err != nil {
		t.Fatal(err)
	}
	if !hasSlug(t, s, c.ID, pc.ID, "flanking") {
		t.Fatal("the tag was cleared by the very check that created it")
	}

	// Turn 6 is the next exchange: it applies, and then it is spent.
	cleared, err := s.ExpireExchange(ctx, c.ID, 6)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared) != 1 || cleared[0].Slug != "flanking" {
		t.Fatalf("cleared %+v, want just flanking", cleared)
	}
	if hasSlug(t, s, c.ID, pc.ID, "flanking") {
		t.Error("the exchange tag outlived its exchange")
	}
	if !hasSlug(t, s, c.ID, pc.ID, "cornered") {
		t.Error("a scene tag was cleared by an exchange ending")
	}
}

func hasSlug(t *testing.T, s *Store, campaignID, ownerID, slug string) bool {
	t.Helper()
	tags, err := s.ActiveTags(context.Background(), campaignID, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tg := range tags {
		if tg.Slug == slug {
			return true
		}
	}
	return false
}

// A removal is stamped with the turn it happened on. rules.Effect carries a Tag only for an
// ADD, so reading the turn off the effect stamped every retirement with the zero value: the
// tag history said the wound was healed before the campaign began.
func TestARemovalRecordsWhenItHappened(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	if _, err := s.AddTag(ctx, c.ID, tag("guarded", "en guardia", 1, rules.ScopeScene, "bandit-1", 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyEffects(ctx, c.ID, []rules.Effect{
		{Op: rules.OpRemove, OwnerID: "bandit-1", Slug: "guarded"},
	}, 9); err != nil {
		t.Fatal(err)
	}

	var removed int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT removed_turn FROM tags WHERE campaign_id = ? AND owner_id = ? AND slug = ?`,
		c.ID, "bandit-1", "guarded").Scan(&removed); err != nil {
		t.Fatal(err)
	}
	if removed != 9 {
		t.Errorf("removed_turn = %d, want 9", removed)
	}
}
