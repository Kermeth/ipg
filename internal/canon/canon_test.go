package canon

import (
	"errors"
	"strings"
	"testing"
)

// A fixed counter makes budget behaviour exact rather than dependent on a tokeniser.
func words(s string) (int, error) { return len(strings.Fields(s)), nil }

func entries() []Entry {
	return []Entry{
		{Kind: "tone", Text: "Grim and folkloric", Weight: 3},
		{Kind: "premise", Text: "The world is on the verge of apocalypse", Weight: 5},
		{Kind: "law", Text: "Magic is chaotic", Weight: 5},
		{Kind: "premise", Text: "Political enemies are in open conflict", Weight: 4},
	}
}

func TestHeaviestEntriesComeFirst(t *testing.T) {
	block, err := Build(entries(), 1000, words)
	if err != nil {
		t.Fatal(err)
	}
	if block.Included != 4 || block.Omitted != 0 {
		t.Fatalf("included %d omitted %d", block.Included, block.Omitted)
	}

	lines := strings.Split(block.Text, "\n")
	// Weight 5 entries lead; the weight-3 tone note trails.
	if !strings.Contains(lines[0], "apocalypse") && !strings.Contains(lines[0], "Magic") {
		t.Errorf("first line is not a weight-5 entry: %q", lines[0])
	}
	if !strings.Contains(lines[3], "Grim") {
		t.Errorf("last line should be the lightest entry, got %q", lines[3])
	}
}

// Ties keep the caller's order, so precedence within a weight is controllable.
func TestEqualWeightsKeepInputOrder(t *testing.T) {
	in := []Entry{
		{Kind: "law", Text: "First", Weight: 5},
		{Kind: "law", Text: "Second", Weight: 5},
		{Kind: "law", Text: "Third", Weight: 5},
	}
	block, _ := Build(in, 1000, words)
	lines := strings.Split(block.Text, "\n")
	for i, want := range []string{"First", "Second", "Third"} {
		if !strings.Contains(lines[i], want) {
			t.Errorf("line %d = %q, want %q", i, lines[i], want)
		}
	}
}

// The budget is the whole point: a player who writes forty rules must not silently push
// memory out of the prompt.
func TestBudgetTrimsLightestFirst(t *testing.T) {
	// Each rendered line costs its word count; allow only the two heaviest.
	block, err := Build(entries(), 14, words)
	if err != nil {
		t.Fatal(err)
	}
	if block.Omitted == 0 {
		t.Fatal("expected entries to be omitted")
	}
	if strings.Contains(block.Text, "Grim") {
		t.Error("the lightest entry survived while heavier ones were cut")
	}
	if block.Tokens > 14 {
		t.Errorf("used %d tokens against a budget of 14", block.Tokens)
	}
	if !block.OverBudget() {
		t.Error("OverBudget should report the trim")
	}
}

// An entry that does not fit is skipped, never truncated: half a world rule can read as a
// contradiction of the rule it came from.
func TestEntriesAreSkippedNotTruncated(t *testing.T) {
	in := []Entry{
		{Kind: "law", Text: "a b c d e f g h i j", Weight: 5},
		{Kind: "law", Text: "short", Weight: 1},
	}
	block, _ := Build(in, 4, words)
	if strings.Contains(block.Text, "a b c") {
		t.Error("a long entry was partially included")
	}
	// The small one still fits and should be kept even though it is lighter.
	if !strings.Contains(block.Text, "short") {
		t.Errorf("a fitting entry was dropped: %q", block.Text)
	}
	if block.Included != 1 || block.Omitted != 1 {
		t.Errorf("included %d omitted %d", block.Included, block.Omitted)
	}
}

func TestZeroBudgetOmitsEverything(t *testing.T) {
	block, err := Build(entries(), 0, words)
	if err != nil {
		t.Fatal(err)
	}
	if block.Text != "" || block.Included != 0 || block.Omitted != 4 {
		t.Fatalf("%+v", block)
	}
}

func TestEmptyInput(t *testing.T) {
	block, err := Build(nil, 100, words)
	if err != nil || block.Text != "" || block.Omitted != 0 {
		t.Fatalf("%+v %v", block, err)
	}
}

// A tenet must name its faction, or the model cannot tell whose code it is reading.
func TestTenetsCarryTheirFaction(t *testing.T) {
	block, _ := Build([]Entry{
		{Kind: "tenet", Text: "Never abandon a comrade", Weight: 4, Source: "Warriors of Winda"},
	}, 100, words)

	if !strings.Contains(block.Text, "Warriors of Winda") {
		t.Errorf("faction name missing: %q", block.Text)
	}
	if !strings.Contains(block.Text, "tenet") {
		t.Errorf("kind missing: %q", block.Text)
	}
}

func TestCounterErrorsPropagate(t *testing.T) {
	boom := errors.New("tokeniser unavailable")
	if _, err := Build(entries(), 100, func(string) (int, error) { return 0, boom }); !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
}

func TestNilCounterFallsBackToEstimate(t *testing.T) {
	block, err := Build(entries(), 1000, nil)
	if err != nil {
		t.Fatal(err)
	}
	if block.Included != 4 || block.Tokens == 0 {
		t.Fatalf("%+v", block)
	}
}

// The estimate must not under-report, or canon silently overruns the real budget and
// pushes memory out of the prompt.
func TestEstimateIsPessimistic(t *testing.T) {
	text := "The world is on the verge of apocalypse and magic is chaotic"
	got, err := Estimate(text)
	if err != nil {
		t.Fatal(err)
	}
	// A real tokeniser lands near one token per word for plain English prose.
	if wordCount := len(strings.Fields(text)); got < wordCount {
		t.Errorf("estimated %d tokens for %d words; under-estimating is the dangerous direction",
			got, wordCount)
	}
	if n, _ := Estimate(""); n != 0 {
		t.Errorf("empty string estimated at %d", n)
	}
}
