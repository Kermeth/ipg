package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/memory"
)

// The plan's headline claim, end to end through the database: an NPC who was not present
// cannot know what happened, telling them makes them know it, and none of it depends on the
// model choosing to play along.
func TestWitnessScopingThroughTheDigest(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	c, pc, err := s.CreateCampaign(ctx, NewCampaign{Name: "Memory", CharacterName: "Aria"})
	if err != nil {
		t.Fatal(err)
	}
	torvin, _ := s.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt.")
	barkeep, _ := s.CreateNPC(ctx, c.ID, "Barkeep", "A tired publican.", "Wry.")

	// Something happens in the dungeon. Only Aria and Torvin are there.
	fact, err := s.AddFact(ctx, Fact{
		CampaignID: c.ID, Text: "Aria killed the miller in the dungeon",
		CreatedTurn: 5, Salience: 5, Witnesses: []string{pc.ID, torvin.ID},
	})
	if err != nil {
		t.Fatal(err)
	}

	digestFor := func(npc Character) string {
		t.Helper()
		facts, err := s.FactsKnownBy(ctx, c.ID, npc.ID, "what happened to the miller", 5)
		if err != nil {
			t.Fatal(err)
		}
		mf := make([]memory.Fact, 0, len(facts))
		for _, f := range facts {
			mf = append(mf, memory.Fact{Text: f.Text, Salience: f.Salience, Turn: f.CreatedTurn})
		}
		d, err := memory.Build(memory.DigestInput{
			Name: npc.Name, PlayerName: pc.Name, Persona: npc.Persona,
			Facts: mf, CurrentTurn: 10,
		}, memory.DefaultBudget, nil)
		if err != nil {
			t.Fatal(err)
		}
		return d.Text
	}

	// Torvin was there: it is in what he is handed.
	if !strings.Contains(digestFor(torvin), "killed the miller") {
		t.Errorf("a witness was not given what he saw:\n%s", digestFor(torvin))
	}

	// The barkeep never left the tavern. The knowledge is not in his prompt at all, so he
	// cannot reveal it however he is questioned.
	if strings.Contains(digestFor(barkeep), "killed the miller") {
		t.Fatalf("an absent NPC was handed a secret:\n%s", digestFor(barkeep))
	}

	// Aria tells him. One insert.
	if err := s.AddWitness(ctx, fact.ID, barkeep.ID); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(digestFor(barkeep), "killed the miller") {
		t.Fatalf("being told did not reach the digest:\n%s", digestFor(barkeep))
	}
}

// A long campaign must not slow down or bloat: the digest is rebuilt every time an NPC
// speaks, so retrieval has to stay bounded however much has been recorded.
func TestDigestStaysBoundedAcrossALongCampaign(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	c, pc, _ := s.CreateCampaign(ctx, NewCampaign{Name: "Long", CharacterName: "Aria"})
	torvin, _ := s.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt.")

	// Five hundred turns of accumulated memory.
	for i := 0; i < 250; i++ {
		if _, err := s.AddFact(ctx, Fact{
			CampaignID: c.ID, Text: "Something happened involving the caravan and the guild",
			CreatedTurn: i, Salience: i%5 + 1, Witnesses: []string{pc.ID, torvin.ID},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddEpisode(ctx, Episode{
			CampaignID: c.ID, EntityID: torvin.ID,
			Text: "He remembers a detail about the forge", Salience: i%5 + 1, CreatedTurn: i,
		}); err != nil {
			t.Fatal(err)
		}
	}

	facts, err := s.FactsKnownBy(ctx, c.ID, torvin.ID, "the guild caravan", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 5 {
		t.Fatalf("retrieval returned %d facts; it must stay bounded", len(facts))
	}
	// The most significant memories, not merely the newest.
	for _, f := range facts {
		if f.Salience != 5 {
			t.Errorf("retrieval returned salience %d ahead of a 5", f.Salience)
		}
	}

	episodes, _ := s.EpisodesFor(ctx, c.ID, torvin.ID, 5)
	mf := make([]memory.Fact, 0, len(facts))
	for _, f := range facts {
		mf = append(mf, memory.Fact{Text: f.Text, Salience: f.Salience, Turn: f.CreatedTurn})
	}
	me := make([]memory.Episode, 0, len(episodes))
	for _, e := range episodes {
		me = append(me, memory.Episode{Text: e.Text, Salience: e.Salience, Turn: e.CreatedTurn})
	}

	d, err := memory.Build(memory.DigestInput{
		Name: "Torvin", PlayerName: "Aria", Persona: "A smith.",
		Facts: mf, Episodes: me, CurrentTurn: 250,
	}, memory.DefaultBudget, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.Tokens > memory.DefaultBudget {
		t.Errorf("digest used %d tokens against a budget of %d", d.Tokens, memory.DefaultBudget)
	}
	if !strings.Contains(d.Text, "You are Torvin") {
		t.Error("identity was crowded out by memories")
	}
}

// Canon must survive summarisation forever: it is authored, not remembered.
func TestCanonIsUnaffectedByChronicling(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	c, _ := newCampaign(t, s)

	rule, err := s.CreateWorldRule(ctx, WorldRule{
		CampaignID: c.ID, Kind: KindLaw, Text: "Magic is chaotic", Weight: 5, Active: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Two hundred turns of chronicle activity.
	for i := 0; i < 200; i++ {
		if _, err := s.AddSummary(ctx, Summary{
			CampaignID: c.ID, Level: LevelScene, CoversFrom: i, CoversTo: i + 1,
			Text: "A scene happened",
		}); err != nil {
			t.Fatal(err)
		}
	}

	rules, err := s.WorldRules(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 || rules[0].ID != rule.ID || rules[0].Text != "Magic is chaotic" {
		t.Fatalf("canon changed under chronicling: %+v", rules)
	}
}

// Contradictions are suggestions, never actions.
func TestContradictionsAreReviewableAndDismissable(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	c, _ := newCampaign(t, s)

	con, err := s.AddContradiction(ctx, Contradiction{
		CampaignID: c.ID, RuleID: "rul_dead", Detail: "The miller returned from the dead",
		AtTurn: 12,
	})
	if err != nil {
		t.Fatal(err)
	}

	open, err := s.OpenContradictions(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].RuleID != "rul_dead" {
		t.Fatalf("%+v", open)
	}

	if err := s.DismissContradiction(ctx, con.ID); err != nil {
		t.Fatal(err)
	}
	if open, _ = s.OpenContradictions(ctx, c.ID); len(open) != 0 {
		t.Errorf("dismissed contradiction still open: %+v", open)
	}

	if _, err := s.AddContradiction(ctx, Contradiction{CampaignID: c.ID, Detail: "  "}); err == nil {
		t.Error("an empty contradiction should be rejected")
	}
}
