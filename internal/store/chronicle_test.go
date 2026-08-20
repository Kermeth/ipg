package store

import (
	"context"
	"testing"
)

// The claim the whole NPC-knowledge design rests on: an NPC who was not there cannot
// retrieve what happened, and telling them makes them know it.
func TestWitnessScopingHidesAndRevealsFacts(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)
	torvin, _ := s.CreateNPC(ctx, c.ID, "Torvin", "", "")
	barkeep, _ := s.CreateNPC(ctx, c.ID, "Barkeep", "", "")

	fact, err := s.AddFact(ctx, Fact{
		CampaignID: c.ID, Text: "The player killed the miller in the dungeon",
		CreatedTurn: 5, Salience: 5,
		Witnesses: []string{pc.ID, torvin.ID},
	})
	if err != nil {
		t.Fatalf("AddFact: %v", err)
	}

	// Torvin was there.
	known, err := s.FactsKnownBy(ctx, c.ID, torvin.ID, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(known) != 1 {
		t.Fatalf("witness cannot recall what they saw: %+v", known)
	}

	// The barkeep never left the tavern and must not know.
	known, err = s.FactsKnownBy(ctx, c.ID, barkeep.ID, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(known) != 0 {
		t.Fatalf("an absent NPC retrieved a fact they never witnessed: %+v", known)
	}

	// Telling them is one insert, and now they know.
	if err := s.AddWitness(ctx, fact.ID, barkeep.ID); err != nil {
		t.Fatal(err)
	}
	known, _ = s.FactsKnownBy(ctx, c.ID, barkeep.ID, "", 10)
	if len(known) != 1 {
		t.Fatal("being told did not make the fact known")
	}

	// Telling them twice is not a duplicate.
	if err := s.AddWitness(ctx, fact.ID, barkeep.ID); err != nil {
		t.Fatal(err)
	}
	if known, _ = s.FactsKnownBy(ctx, c.ID, barkeep.ID, "", 10); len(known) != 1 {
		t.Fatalf("duplicate witness produced %d facts", len(known))
	}
}

// FTS5 retrieval must find a fact by keyword — and still respect witness scoping, since a
// search that leaked would undo the whole model.
func TestFactSearchIsKeywordFilteredAndStillScoped(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)
	torvin, _ := s.CreateNPC(ctx, c.ID, "Torvin", "", "")

	for _, spec := range []struct {
		text    string
		witness string
	}{
		{"The miller was found dead beside the river", pc.ID},
		{"A caravan arrived carrying salt and iron", torvin.ID},
		{"Torvin forged a blade for the captain", torvin.ID},
	} {
		if _, err := s.AddFact(ctx, Fact{
			CampaignID: c.ID, Text: spec.text, CreatedTurn: 1, Salience: 3,
			Witnesses: []string{spec.witness},
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Torvin searching for "caravan" finds his own memory.
	got, err := s.FactsKnownBy(ctx, c.ID, torvin.ID, "what about the caravan?", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Text[:9] != "A caravan" {
		t.Fatalf("keyword search returned %+v", got)
	}

	// Searching for the miller finds nothing, because he did not witness it.
	got, err = s.FactsKnownBy(ctx, c.ID, torvin.ID, "tell me about the miller", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("search leaked a fact past witness scoping: %+v", got)
	}
}

// A player sentence is full of punctuation and FTS5 operators; an unescaped query would
// fail the whole retrieval rather than return nothing.
func TestSearchSurvivesHostileInput(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	if _, err := s.AddFact(ctx, Fact{
		CampaignID: c.ID, Text: "The miller was found dead", CreatedTurn: 1, Salience: 3,
		Witnesses: []string{pc.ID},
	}); err != nil {
		t.Fatal(err)
	}

	for _, query := range []string{
		`"unterminated`, `AND OR NOT`, `miller* NEAR/2 dead`, `-- drop table`,
		`(((`, `^`, `a`, `¿qué pasó con el molinero?`, "",
	} {
		if _, err := s.FactsKnownBy(ctx, c.ID, pc.ID, query, 5); err != nil {
			t.Errorf("query %q failed: %v", query, err)
		}
	}
}

func TestFTSQueryConstruction(t *testing.T) {
	cases := map[string]string{
		"":                "",
		"a of":            "", // too short to be worth the noise
		"miller":          `"miller"`,
		"the dead miller": `"dead" OR "miller"`, // "the" is a stopword
		// Common question words carry no signal and would match everything.
		"what about the caravan?": `"caravan"`,
		"dime sobre el molinero":  `"molinero"`,
		`"quoted" AND (stuff)`:    `"quoted" OR "stuff"`,
	}
	for in, want := range cases {
		if got := ftsQuery(in); got != want {
			t.Errorf("ftsQuery(%q) = %q, want %q", in, got, want)
		}
	}
	// A long sentence must not match everything.
	long := "one two three four five six seven eight nine ten eleven twelve"
	if got := ftsQuery(long); len(got) == 0 || countTerms(got) > 8 {
		t.Errorf("long query produced %d terms", countTerms(got))
	}
}

func countTerms(q string) int {
	if q == "" {
		return 0
	}
	n := 1
	for i := 0; i+4 <= len(q); i++ {
		if q[i:i+4] == " OR " {
			n++
		}
	}
	return n
}

func TestEpisodesRankedBySalience(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)
	torvin, _ := s.CreateNPC(ctx, c.ID, "Torvin", "", "")

	for _, spec := range []struct {
		text     string
		salience int
	}{
		{"They bought him a drink", 1},
		{"They saved his life at the ford", 5},
		{"They asked about the weather", 1},
	} {
		if _, err := s.AddEpisode(ctx, Episode{
			CampaignID: c.ID, EntityID: torvin.ID, Text: spec.text,
			Salience: spec.salience, CreatedTurn: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}

	got, err := s.EpisodesFor(ctx, c.ID, torvin.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d episodes", len(got))
	}
	if got[0].Salience != 5 {
		t.Errorf("the defining memory should lead: %+v", got[0])
	}

	// Another NPC's memories are their own.
	other, _ := s.CreateNPC(ctx, c.ID, "Barkeep", "", "")
	if got, _ := s.EpisodesFor(ctx, c.ID, other.ID, 10); len(got) != 0 {
		t.Errorf("episodes leaked across entities: %+v", got)
	}

	if _, err := s.AddEpisode(ctx, Episode{CampaignID: c.ID, Text: "orphan"}); err == nil {
		t.Error("an episode with no entity should be rejected")
	}
}

// Salience is clamped rather than rejected: the chronicler proposes it unattended and must
// not be able to weight a triviality above everything else.
func TestSalienceIsClamped(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	for _, spec := range []struct{ set, want int }{{99, 5}, {-4, 1}, {0, 1}, {3, 3}} {
		f, err := s.AddFact(ctx, Fact{
			CampaignID: c.ID, Text: "something happened", Salience: spec.set,
			CreatedTurn: 1, Witnesses: []string{pc.ID},
		})
		if err != nil {
			t.Fatal(err)
		}
		if f.Salience != spec.want {
			t.Errorf("salience %d stored as %d, want %d", spec.set, f.Salience, spec.want)
		}
	}
}

func TestSummariesRoundTripChronologically(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	for _, spec := range []struct {
		from, to int
		text     string
	}{
		{0, 10, "They arrived in the village"},
		{10, 20, "They found the miller dead"},
		{20, 30, "They confronted the guild"},
	} {
		if _, err := s.AddSummary(ctx, Summary{
			CampaignID: c.ID, Level: LevelScene,
			CoversFrom: spec.from, CoversTo: spec.to, Text: spec.text,
		}); err != nil {
			t.Fatal(err)
		}
	}

	got, err := s.Summaries(ctx, c.ID, LevelScene, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d summaries", len(got))
	}
	if got[0].CoversFrom != 0 || got[2].CoversFrom != 20 {
		t.Errorf("summaries should read oldest first: %+v", got)
	}
	// Levels do not mix.
	if got, _ := s.Summaries(ctx, c.ID, LevelArc, 10); len(got) != 0 {
		t.Errorf("arc level returned scene summaries: %+v", got)
	}
	if _, err := s.AddSummary(ctx, Summary{CampaignID: c.ID, Level: "vibes", Text: "x"}); err == nil {
		t.Error("an unknown level should be rejected")
	}
}

// Without an audit trail a bad chronicler pass is undiagnosable: a corrupted campaign with
// no way to tell which pass did it.
func TestChronicleLogRecordsProposedAndApplied(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	if err := s.LogChronicle(ctx, c.ID, 12, `{"raw":"model output"}`, `{"applied":"after clamping"}`); err != nil {
		t.Fatal(err)
	}
	var payload, applied string
	var turn int
	if err := s.db.QueryRowContext(ctx,
		`SELECT at_turn, payload, applied FROM chronicle_log WHERE campaign_id = ?`,
		c.ID).Scan(&turn, &payload, &applied); err != nil {
		t.Fatal(err)
	}
	if turn != 12 || payload == "" || applied == "" {
		t.Errorf("log incomplete: turn=%d payload=%q applied=%q", turn, payload, applied)
	}
}
