package memory

import (
	"fmt"
	"strings"
	"testing"

	"ipg/internal/rules"
)

func words(s string) (int, error) { return len(strings.Fields(s)), nil }

func torvin() DigestInput {
	return DigestInput{
		Name:              "Torvin",
		PlayerName:        "Aria",
		Persona:           "A greying smith with burn-scarred forearms.",
		Voice:             "Blunt. Short sentences. Never says goodbye.",
		LongTermGoal:      "Reclaim his family's forge",
		ShortTermGoal:     "Find leverage over the guild",
		GoalStatus:        "blocked",
		NextStep:          "Question the caravan master",
		Disposition:       2,
		DispositionReason: "avenged his captain",
		Tags: []rules.Tag{
			{Slug: "wounded", Label: "wounded", Polarity: -1},
			{Slug: "owed-a-favour", Label: "owed a favour", Polarity: 1},
		},
		Factions: []Faction{{
			Name:           "Warriors of Winda",
			Rank:           "captain",
			Tenets:         []string{"Never leave a comrade behind", "Speak Winda's name before battle"},
			Standing:       2,
			StandingReason: "they avenged their captain",
		}},
		CurrentTurn: 40,
	}
}

// Everything that makes an NPC themselves must reach the prompt.
func TestDigestCarriesIdentityGoalsAndFeeling(t *testing.T) {
	d, err := Build(torvin(), 1000, words)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"You are Torvin",
		"greying smith",
		"Blunt. Short sentences",
		"Reclaim his family's forge",
		"Find leverage over the guild",
		"blocked",
		"Question the caravan master",
		"you trust them",      // disposition rendered in words
		"avenged his captain", // and its reason
		"Warriors of Winda",
		"Never leave a comrade behind",
		"-wounded",
		"+owed a favour",
	} {
		if !strings.Contains(d.Text, want) {
			t.Errorf("digest missing %q:\n%s", want, d.Text)
		}
	}
}

// A model acts on "you distrust them" far more reliably than on "-2".
func TestDispositionIsRenderedInWordsNotNumbers(t *testing.T) {
	for v, want := range map[int]string{
		-3: "you hate them",
		-2: "you distrust them",
		-1: "you are wary of them",
		1:  "you are warm toward them",
		2:  "you trust them",
		3:  "you are devoted to them",
	} {
		in := torvin()
		in.Disposition = v
		in.DispositionReason = ""
		d, _ := Build(in, 1000, words)
		if !strings.Contains(d.Text, want) {
			t.Errorf("disposition %d rendered without %q:\n%s", v, want, d.Text)
		}
		if strings.Contains(d.Text, fmt.Sprintf("%d", v)) && v != 0 {
			t.Errorf("disposition %d leaked as a number", v)
		}
	}

	// Neutral with no reason says nothing at all rather than padding the prompt.
	in := torvin()
	in.Disposition, in.DispositionReason = 0, ""
	d, _ := Build(in, 1000, words)
	if strings.Contains(d.Text, "How you feel") {
		t.Error("a neutral disposition with no reason should be omitted")
	}
}

// The point of factions: authoring the code once shapes every member.
func TestFactionCodeReachesTheMember(t *testing.T) {
	d, _ := Build(torvin(), 1000, words)
	if !strings.Contains(d.Text, "You are captain of Warriors of Winda") {
		t.Errorf("rank and faction missing:\n%s", d.Text)
	}
	if !strings.Contains(d.Text, "Warriors of Winda holds them in high regard") {
		t.Errorf("player standing did not reach the member:\n%s", d.Text)
	}
}

// Identity and goals must survive a squeeze; extra memories are what gets cut.
func TestBudgetKeepsIdentityAndDropsMemoriesFirst(t *testing.T) {
	in := torvin()
	for i := 0; i < 40; i++ {
		in.Episodes = append(in.Episodes, Episode{
			Text: fmt.Sprintf("A forgettable thing happened number %d", i), Salience: 1, Turn: i,
		})
	}

	d, err := Build(in, 90, words)
	if err != nil {
		t.Fatal(err)
	}
	if d.Tokens > 90 {
		t.Fatalf("used %d tokens against a budget of 90", d.Tokens)
	}
	if !strings.Contains(d.Text, "You are Torvin") {
		t.Error("identity was dropped under pressure; it must never be")
	}
	if !strings.Contains(d.Text, "Reclaim his family's forge") {
		t.Error("goals were dropped under pressure")
	}
	if strings.Count(d.Text, "A forgettable thing") > 10 {
		t.Error("memories were not trimmed")
	}
}

// A vivid memory from long ago should outrank a trivial one from last turn.
func TestRankingPrefersSalienceOverRecency(t *testing.T) {
	in := torvin()
	in.Episodes = []Episode{
		{Text: "The player bought him a drink", Salience: 1, Turn: 39},
		{Text: "The player saved his life at the ford", Salience: 5, Turn: 4},
	}

	d, _ := Build(in, 1000, words)
	saved := strings.Index(d.Text, "saved his life")
	drink := strings.Index(d.Text, "bought him a drink")
	if saved < 0 || drink < 0 {
		t.Fatalf("both memories should be present:\n%s", d.Text)
	}
	if saved > drink {
		t.Error("a vivid old memory should outrank a trivial recent one")
	}
}

// ...but recency still matters between memories of equal weight.
func TestRecencyBreaksTiesBetweenEqualSalience(t *testing.T) {
	in := torvin()
	in.Episodes = []Episode{
		{Text: "Old middling event", Salience: 3, Turn: 1},
		{Text: "Recent middling event", Salience: 3, Turn: 39},
	}
	d, _ := Build(in, 1000, words)
	if strings.Index(d.Text, "Recent middling") > strings.Index(d.Text, "Old middling") {
		t.Error("with equal salience the recent memory should come first")
	}
}

func TestEmptyEntityStillProducesSomething(t *testing.T) {
	d, err := Build(DigestInput{Name: "A stranger"}, 200, words)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Text, "You are A stranger") {
		t.Errorf("bare digest: %q", d.Text)
	}
	// Nothing else should be invented to fill space.
	for _, absent := range []string{"What you want", "How you feel", "Currently affecting", "What you remember"} {
		if strings.Contains(d.Text, absent) {
			t.Errorf("empty section %q was rendered:\n%s", absent, d.Text)
		}
	}
}

func TestZeroBudgetProducesNothing(t *testing.T) {
	d, err := Build(torvin(), 0, words)
	if err != nil || d.Text != "" {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestNilCounterFallsBackToEstimate(t *testing.T) {
	d, err := Build(torvin(), 1000, nil)
	if err != nil || d.Tokens == 0 {
		t.Fatalf("%+v %v", d, err)
	}
}

// Digest assembly must stay quick with a large memory store, since it runs every time an
// NPC speaks.
func BenchmarkDigestWithLargeMemory(b *testing.B) {
	in := torvin()
	for i := 0; i < 500; i++ {
		in.Episodes = append(in.Episodes, Episode{
			Text: fmt.Sprintf("Event number %d happened", i), Salience: i%5 + 1, Turn: i,
		})
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Build(in, DefaultBudget, estimate); err != nil {
			b.Fatal(err)
		}
	}
}

// The header is attached to the first memory that fits, and only there. rankedMemories used to
// prepend it as well, so every digest with any memory at all said "What you remember:" twice —
// and the header, being element zero, was counted as a memory that had been omitted.
func TestTheMemoryHeaderAppearsExactlyOnce(t *testing.T) {
	d, err := Build(DigestInput{
		Name: "Torvin",
		Episodes: []Episode{
			{Text: "Kess paid for the ale.", Salience: 3, Turn: 4},
			{Text: "The guild took the forge.", Salience: 5, Turn: 1},
		},
	}, DefaultBudget, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(d.Text, "What you remember:"); n != 1 {
		t.Errorf("the header appears %d times:\n%s", n, d.Text)
	}
	if d.Omitted != 0 {
		t.Errorf("Omitted = %d with room for everything:\n%s", d.Omitted, d.Text)
	}
}

// And when the budget stops the tail, the count is of memories lost — not of memories plus a
// header that was never a memory.
func TestOmittedCountsMemoriesNotTheHeader(t *testing.T) {
	in := DigestInput{
		Name: "Torvin",
		Episodes: []Episode{
			{Text: "The guild took the forge on a wet morning in the ninth year.", Salience: 5, Turn: 1},
			{Text: "Kess paid for the ale and said nothing about the debt.", Salience: 4, Turn: 4},
			{Text: "A stranger asked after the old duke's blade.", Salience: 3, Turn: 6},
		},
	}
	full, err := Build(in, DefaultBudget, nil)
	if err != nil {
		t.Fatal(err)
	}
	if full.Omitted != 0 {
		t.Fatalf("the fixture does not fit its own budget: %+v", full)
	}

	// A budget that admits the identity and one memory, not three.
	head, _ := estimate(identity(in))
	one, _ := estimate("- " + in.Episodes[0].Text + "\n")
	tight, err := Build(in, head+one+8, nil)
	if err != nil {
		t.Fatal(err)
	}
	if tight.Omitted != 2 {
		t.Errorf("Omitted = %d, want 2:\n%s", tight.Omitted, tight.Text)
	}
}
