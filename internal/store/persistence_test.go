package store

import (
	"context"
	"path/filepath"
	"testing"

	"ipg/internal/rules"
)

// The other tests run against :memory:, which proves the SQL is correct but not that
// anything survives the process. This uses a real file and reopens it, which is the claim
// M2 actually makes.
func TestDataSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ipg.db")

	var campaignID, pcID string
	var seed uint64

	func() {
		s, err := Open(path)
		if err != nil {
			t.Fatalf("first open: %v", err)
		}
		defer s.Close()

		c, pc, err := s.CreateCampaign(ctx, NewCampaign{
			Name:          "La Corona Hueca",
			Brief:         "Un reino se pudre desde su capital.",
			NarrativeLang: "es",
			CharacterName: "Aria",
			Persona:       "Una caballero caída en desgracia.",
		})
		if err != nil {
			t.Fatalf("CreateCampaign: %v", err)
		}
		campaignID, pcID, seed = c.ID, pc.ID, c.Seed

		for _, tg := range []rules.Tag{
			{Slug: "sword-training", Label: "adiestramiento con espada", Polarity: 1,
				Scope: rules.ScopePermanent, OwnerID: pc.ID},
			{Slug: "frail", Label: "frágil", Polarity: -1,
				Scope: rules.ScopePermanent, OwnerID: pc.ID},
			{Slug: "wounded", Label: "herido", Polarity: -1,
				Scope: rules.ScopeUntilHealed, OwnerID: pc.ID, CreatedTurn: 3},
		} {
			if _, err := s.AddTag(ctx, c.ID, tg); err != nil {
				t.Fatalf("AddTag(%s): %v", tg.Slug, err)
			}
		}
		if err := s.SetSetting(ctx, "kobold.endpoint", "http://localhost:5001"); err != nil {
			t.Fatal(err)
		}
	}()

	// Reopen: a different Store over the same file, as a restarted app would.
	s, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s.Close()

	c, err := s.Campaign(ctx, campaignID)
	if err != nil {
		t.Fatalf("campaign gone after reopen: %v", err)
	}
	if c.Name != "La Corona Hueca" || c.NarrativeLang != "es" {
		t.Errorf("campaign changed: %+v", c)
	}
	// The seed determines every roll; losing it would silently change the campaign's future.
	if c.Seed != seed {
		t.Errorf("seed changed across reopen: %d -> %d", seed, c.Seed)
	}

	pc, err := s.PlayerCharacter(ctx, campaignID)
	if err != nil {
		t.Fatalf("pc gone: %v", err)
	}
	if pc.ID != pcID || pc.Persona == "" {
		t.Errorf("pc changed: %+v", pc)
	}

	tags, err := s.ActiveTags(ctx, campaignID, pcID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 3 {
		t.Fatalf("got %d tags after reopen", len(tags))
	}
	// Non-ASCII labels must survive the round trip intact.
	byslug := map[string]rules.Tag{}
	for _, tg := range tags {
		byslug[tg.Slug] = tg
	}
	if got := byslug["frail"].Label; got != "frágil" {
		t.Errorf("label %q — accented text did not survive", got)
	}
	if got := byslug["wounded"].CreatedTurn; got != 3 {
		t.Errorf("createdTurn %d, want 3", got)
	}
	if got := byslug["sword-training"].Scope; got != rules.ScopePermanent {
		t.Errorf("scope %q", got)
	}

	if v, _ := s.Setting(ctx, "kobold.endpoint", ""); v != "http://localhost:5001" {
		t.Errorf("setting lost: %q", v)
	}
}

// The engine and the store must agree end to end: resolve an action, persist its effects,
// and see the world change so the next roll is different.
func TestResolveThenPersistClosesTheTagLoop(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	c, pc, err := s.CreateCampaign(ctx, NewCampaign{
		Name: "Loop", CharacterName: "Aria",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTag(ctx, c.ID, rules.Tag{
		Slug: "sword-training", Label: "sword training", Polarity: 1,
		Scope: rules.ScopePermanent, OwnerID: pc.ID,
	}); err != nil {
		t.Fatal(err)
	}

	actorTags, _ := s.ActiveTags(ctx, c.ID, pc.ID)
	banditTags, _ := s.ActiveTags(ctx, c.ID, "bandit-1")

	// Force a partial so the wound lands, by searching turns for the band we want.
	var applied bool
	for turn := 0; turn < 200 && !applied; turn++ {
		res := rules.Resolve(rules.Request{
			Kind: "attack", Seed: c.Seed, Turn: turn,
			Actor:      rules.Participant{ID: pc.ID, Tags: actorTags},
			Target:     &rules.Participant{ID: "bandit-1", Tags: banditTags},
			ActorSlugs: []string{"sword-training"},
			Consequences: rules.Consequences{
				OnPartial: []rules.TagOp{{
					Op: rules.OpAdd, Owner: rules.OwnerTarget, Slug: "wounded",
					Label: "wounded", Polarity: -1, Scope: rules.ScopeUntilHealed,
				}},
			},
		})
		if res.Outcome.Band != rules.Partial {
			continue
		}
		if _, err := s.ApplyEffects(ctx, c.ID, res.Effects, 1); err != nil {
			t.Fatalf("ApplyEffects: %v", err)
		}
		applied = true
	}
	if !applied {
		t.Fatal("never rolled a partial")
	}

	// The world changed: the bandit now carries a wound the next roll can use.
	banditTags, err = s.ActiveTags(ctx, c.ID, "bandit-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(banditTags) != 1 || banditTags[0].Slug != "wounded" {
		t.Fatalf("bandit tags %+v", banditTags)
	}

	// And the engine reads it back as an advantage to the attacker.
	res := rules.Resolve(rules.Request{
		Kind: "attack", Seed: c.Seed, Turn: 1,
		Actor:       rules.Participant{ID: pc.ID, Tags: actorTags},
		Target:      &rules.Participant{ID: "bandit-1", Tags: banditTags},
		ActorSlugs:  []string{"sword-training"},
		TargetSlugs: []string{"wounded"},
	})
	if res.Outcome.Net != 2 { // sword-training(+1), wounded on target inverts to +1
		t.Fatalf("net %d, want 2: %s", res.Outcome.Net, rules.Readout(res))
	}
}
