package store

import (
	"context"
	"testing"

	"ipg/internal/rules"
)

func TestWalkOnIsAnOrdinaryNPCUntilForgotten(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	bandit, err := s.CreateWalkOn(ctx, c.ID, "Bandit")
	if err != nil {
		t.Fatalf("CreateWalkOn: %v", err)
	}
	if !bandit.Ephemeral || bandit.Kind != KindNPC {
		t.Fatalf("walk-on %+v", bandit)
	}

	// It has to be a full member of the cast: the router offers NPCs as people to talk to,
	// the skill check offers them as targets, and a walk-on nobody lists is no use at all.
	npcs, err := s.NPCs(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(npcs) != 1 || npcs[0].ID != bandit.ID || !npcs[0].Ephemeral {
		t.Fatalf("walk-on missing from the cast: %+v", npcs)
	}

	// And it must be able to hold a wound, which is the entire reason it exists.
	if _, err := s.AddTag(ctx, c.ID, rules.Tag{
		Slug: "wounded", Label: "wounded", Polarity: -1,
		Scope: rules.ScopeUntilHealed, OwnerID: bandit.ID,
	}); err != nil {
		t.Fatalf("tagging a walk-on: %v", err)
	}
	tags, err := s.ActiveTags(ctx, c.ID, bandit.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 1 {
		t.Fatalf("tags %+v", tags)
	}
}

func TestForgetWalkOnsKeepsWhatTheStoryKept(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	// An authored NPC is never at risk, whatever their memory footprint.
	torvin, err := s.CreateNPC(ctx, c.ID, "Torvin", "A greying smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}

	forgettable, err := s.CreateWalkOn(ctx, c.ID, "Bandit")
	if err != nil {
		t.Fatal(err)
	}
	// Wounded, but never mentioned again: exactly the case that should not linger.
	if _, err := s.AddTag(ctx, c.ID, rules.Tag{
		Slug: "wounded", Label: "wounded", Polarity: -1,
		Scope: rules.ScopeUntilHealed, OwnerID: forgettable.ID,
	}); err != nil {
		t.Fatal(err)
	}

	witness, err := s.CreateWalkOn(ctx, c.ID, "Innkeeper")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFact(ctx, Fact{
		CampaignID: c.ID, Text: "The crown's seal was forged.", Salience: 4,
		Witnesses: []string{witness.ID, pc.ID},
	}); err != nil {
		t.Fatal(err)
	}

	remembered, err := s.CreateWalkOn(ctx, c.ID, "Stableboy")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddEpisode(ctx, Episode{
		CampaignID: c.ID, EntityID: remembered.ID,
		Text: "He saw the rider leave at dawn.", Salience: 3,
	}); err != nil {
		t.Fatal(err)
	}

	wanting, err := s.CreateWalkOn(ctx, c.ID, "Beggar")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetNPCState(ctx, NPCState{
		EntityID: wanting.ID, ShortTermGoal: "Find out who paid the bandits",
		GoalStatus: GoalActive,
	}); err != nil {
		t.Fatal(err)
	}

	kept, err := s.CreateWalkOn(ctx, c.ID, "Guard")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.KeepCharacter(ctx, c.ID, kept.ID); err != nil {
		t.Fatalf("KeepCharacter: %v", err)
	}

	forgotten, err := s.ForgetWalkOns(ctx, c.ID)
	if err != nil {
		t.Fatalf("ForgetWalkOns: %v", err)
	}
	if len(forgotten) != 1 || forgotten[0] != "Bandit" {
		t.Fatalf("forgot %v, want only the Bandit", forgotten)
	}

	npcs, err := s.NPCs(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	survivors := map[string]bool{}
	for _, n := range npcs {
		survivors[n.Name] = true
	}
	for _, name := range []string{"Torvin", "Innkeeper", "Stableboy", "Beggar", "Guard"} {
		if !survivors[name] {
			t.Errorf("%s was forgotten but the story had kept them", name)
		}
	}
	if survivors["Bandit"] {
		t.Error("the bandit survived")
	}
	_ = torvin

	// The forgotten character's tags go too, or the campaign accumulates state owned by
	// somebody nobody can name.
	tags, err := s.ActiveTags(ctx, c.ID, forgettable.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 0 {
		t.Errorf("a forgotten walk-on left %d tags behind", len(tags))
	}
}

func TestForgetWalkOnsIsSafeWithNothingToDo(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	forgotten, err := s.ForgetWalkOns(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(forgotten) != 0 {
		t.Errorf("forgot %v in a campaign with no walk-ons", forgotten)
	}
}
