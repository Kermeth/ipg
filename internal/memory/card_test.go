package memory

import (
	"strings"
	"testing"

	"ipg/internal/rules"
)

func fullCard() Card {
	return Card{
		Appearance:    "Thick through the shoulders, two fingers short on the left hand.",
		Manner:        "Keeps working while you talk.",
		Background:    "Third generation at the Hollow Forge.",
		Beliefs:       "A debt is a debt. Steel does not lie.",
		Fears:         "That his son takes the guild's coin.",
		Relationships: "Mira, estranged. Guildmaster Vale, owes him and hates him.",
		Secrets:       "He forged the blade that killed the old duke.",
		Speech:        `"Empty pockets don't pay for steel."`,
	}
}

// The three fields the Narrator must never see, and why each one is dangerous there.
func TestCardBlockWithholdsWhatTheNarratorMustNotHave(t *testing.T) {
	block, err := CardBlock(fullCard(), CardBudget, words)
	if err != nil {
		t.Fatal(err)
	}
	// A secret in the Narrator's window is in its prose within a few turns.
	if strings.Contains(block.Text, "killed the old duke") {
		t.Error("the Narrator was given a secret")
	}
	// "Never speak for the player" is the most repeated line in that prompt; speech samples
	// are the tool for breaking it.
	if strings.Contains(block.Text, "Empty pockets") {
		t.Error("the Narrator was given speech samples")
	}
	if strings.Contains(block.Text, "Secrets") || strings.Contains(block.Text, "Speech") {
		t.Error("a withheld field's heading leaked, which invites the model to fill it")
	}
	// Everything it should have, it has.
	for _, want := range []string{"Thick through the shoulders", "Keeps working", "Hollow Forge", "Mira", "A debt is a debt", "his son"} {
		if !strings.Contains(block.Text, want) {
			t.Errorf("missing %q from:\n%s", want, block.Text)
		}
	}
	// Describing people is the Narrator's job, so appearance leads.
	if !strings.HasPrefix(block.Text, "Appearance:") {
		t.Errorf("appearance is not first:\n%s", block.Text)
	}
}

// Skip a field that does not fit and keep scanning: a short one further down is still worth
// having. Truncating instead would produce half a description of a person.
func TestCardBlockSkipsRatherThanTruncates(t *testing.T) {
	c := Card{
		Appearance: strings.Repeat("a long description ", 40),
		Manner:     "Brisk.",
	}
	block, err := CardBlock(c, 12, words)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(block.Text, "a long description a long") {
		t.Error("a field was truncated instead of skipped")
	}
	if !strings.Contains(block.Text, "Brisk.") {
		t.Errorf("the scan stopped at the first refusal instead of continuing:\n%s", block.Text)
	}
	if block.Omitted != 1 {
		t.Errorf("Omitted = %d, want 1", block.Omitted)
	}
	if block.Tokens > 12 {
		t.Errorf("Tokens = %d, over budget", block.Tokens)
	}
}

func TestEmptyCardRendersNothing(t *testing.T) {
	block, err := CardBlock(Card{}, CardBudget, words)
	if err != nil {
		t.Fatal(err)
	}
	if block.Text != "" {
		t.Errorf("an empty card rendered %q", block.Text)
	}
	if !(Card{}).Empty() || fullCard().Empty() {
		t.Error("Empty is wrong")
	}
	// Zero budget is a legitimate way to switch the block off.
	if b, _ := CardBlock(fullCard(), 0, words); b.Text != "" {
		t.Error("a zero budget still rendered")
	}
}

// The NPC ordering is the inversion of the Narrator's, and the inversion is the point.
func TestDigestCardIsOrderedForSomeoneBeingThemselves(t *testing.T) {
	d, err := Build(DigestInput{Name: "Torvin", Card: fullCard()}, DefaultBudget, words)
	if err != nil {
		t.Fatal(err)
	}
	manner := strings.Index(d.Text, "How you carry yourself")
	appearance := strings.Index(d.Text, "What people see")
	if manner < 0 || appearance < 0 {
		t.Fatalf("card missing from the digest:\n%s", d.Text)
	}
	if manner > appearance {
		t.Error("appearance outranked manner; an NPC has no use for a description of their own face")
	}
	// An NPC does get their secrets — concealing your own is the feature.
	if !strings.Contains(d.Text, "killed the old duke") {
		t.Error("an NPC was not told their own secret")
	}
	// Second person throughout: this character IS the model.
	if strings.Contains(d.Text, "Appearance:") {
		t.Error("the third-person rendering leaked into a digest")
	}
}

// The sub-budget exists so the two cannot starve each other. Without it a richly written card
// pushes out every remembered episode.
func TestCardCannotStarveMemories(t *testing.T) {
	in := DigestInput{
		Name: "Torvin",
		Card: Card{
			Manner:        strings.Repeat("manner ", 200),
			Beliefs:       strings.Repeat("beliefs ", 200),
			Fears:         strings.Repeat("fears ", 200),
			Secrets:       strings.Repeat("secrets ", 200),
			Relationships: strings.Repeat("relationships ", 200),
		},
		Episodes:    []Episode{{Text: "He turned the player away at the forge.", Salience: 5, Turn: 1}},
		CurrentTurn: 2,
	}
	d, err := Build(in, DefaultBudget, words)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Text, "turned the player away") {
		t.Errorf("the card ate the memories:\n%s", d.Text)
	}
	if d.Tokens > DefaultBudget {
		t.Errorf("Tokens = %d, over budget %d", d.Tokens, DefaultBudget)
	}
}

// A heading with nothing under it is an invitation to invent. Before the card existed the
// budget almost never ran out before the memory header; now it is the common case.
func TestMemoryHeaderNeverAppearsAlone(t *testing.T) {
	in := DigestInput{
		Name:        "Torvin",
		Episodes:    []Episode{{Text: strings.Repeat("a long remembered thing ", 30), Salience: 5, Turn: 1}},
		CurrentTurn: 2,
	}
	// A budget big enough for identity and the header, and far too small for the memory.
	d, err := Build(in, 8, words)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(d.Text, "What you remember") {
		t.Errorf("a dangling memory header was rendered:\n%s", d.Text)
	}
	if d.Omitted == 0 {
		t.Error("the dropped memory was not reported")
	}
}

// Omitted was a boolean wearing an integer's clothes: the loop broke after the first refusal
// and counted one, whatever the length of the tail.
func TestOmittedCountsTheWholeTail(t *testing.T) {
	var episodes []Episode
	for i := 0; i < 10; i++ {
		episodes = append(episodes, Episode{Text: "something that happened", Salience: 3, Turn: 1})
	}
	in := DigestInput{Name: "Torvin", Episodes: episodes, CurrentTurn: 2}

	// Room for identity, the header and about two memories.
	d, err := Build(in, 14, words)
	if err != nil {
		t.Fatal(err)
	}
	kept := strings.Count(d.Text, "something that happened")
	if kept == 0 || kept == 10 {
		t.Fatalf("the budget did not bite: kept %d of 10", kept)
	}
	if want := 10 - kept; d.Omitted != want {
		t.Errorf("Omitted = %d, want %d (kept %d of 10)", d.Omitted, want, kept)
	}
}

// A skipped section must not stop the scan: a lighter one after it is still worth having.
func TestABlockThatDoesNotFitDoesNotEndTheDigest(t *testing.T) {
	in := DigestInput{
		Name:         "Torvin",
		LongTermGoal: strings.Repeat("an extremely long standing ambition ", 30),
		Tags:         []rules.Tag{{Slug: "wounded", Label: "wounded", Polarity: -1}},
	}
	d, err := Build(in, 12, words)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Text, "-wounded") {
		t.Errorf("the scan stopped at the oversized goals block:\n%s", d.Text)
	}
}
