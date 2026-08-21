package agents

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"ipg/internal/kobold"
	"ipg/internal/rules"
)

// Live reading of a real card. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveReader -v
//
// The unit tests prove a reply is validated correctly. Only this proves a small quantized
// model produces one worth validating — that it finds traits a person would agree with, and
// does not simply return an empty list for a page of prose.
func TestLiveReaderProposesTraitsFromACard(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	cards := []struct {
		name string
		card string
		// want is a trait a reader of the card would expect. Matched loosely: the point is
		// that the reading is grounded, not that it picks one particular slug.
		want []string
	}{{
		name: "Torvin",
		card: "How you carry yourself: Keeps working while you talk. Will not meet your eye until he has decided about you.\n" +
			"What you hold to: A debt is a debt. Steel does not lie. The guild are thieves with paperwork.\n" +
			"What you fear: That his son takes the guild's coin.\n" +
			"Where you came from: Third generation at the Hollow Forge, and forty years at the anvil. Lost the forge to the guild over a debt he never signed for.\n" +
			"What people see when they look at you: Thick through the shoulders, two fingers short on the left hand.",
		want: []string{"smith", "forge", "strong", "stubborn", "hardy", "notorious", "hot-tempered", "outsider"},
	}, {
		name: "Aria",
		card: "How you carry yourself: Talks first, and keeps talking. Never in the same inn twice.\n" +
			"What you hold to: Every lock has a price and every guard has a brother.\n" +
			"Where you came from: Raised in the counting houses, taught to read ledgers before she could ride.\n" +
			"What people see when they look at you: Small, quick, and always half a step towards the door.",
		want: []string{"silver-tongued", "literate", "quick", "stealthy", "well-connected", "notorious", "outsider"},
	}}

	r := NewReader(c)
	for _, tc := range cards {
		t.Run(tc.name, func(t *testing.T) {
			// Three runs: one reading proves the call works, three prove it is not a fluke.
			var empty int
			for run := 0; run < 3; run++ {
				start := time.Now()
				reading, err := r.Read(ctx, ReaderInput{
					NarrativeLang: "en",
					Name:          tc.name,
					Card:          tc.card,
					Vocabulary:    rules.TraitSlugs(),
					WantShortTerm: true,
				})
				if err != nil {
					t.Fatalf("run %d: %v", run, err)
				}
				t.Logf("run %d in %v — long: %q short: %q", run, time.Since(start).Round(time.Millisecond),
					reading.LongTermGoal, reading.ShortTermGoal)
				for _, p := range reading.Traits {
					sign := "+1"
					if p.Polarity < 0 {
						sign = "-1"
					}
					t.Logf("   %s %-18s %s", sign, p.Slug, p.Why)
				}
				for _, why := range reading.Rejected {
					t.Logf("   REJECTED %s", why)
				}

				if len(reading.Traits) == 0 {
					empty++
					continue
				}
				// Everything that survives validation must be storable as a trait, or the
				// review panel is offering the author something that cannot be accepted.
				for _, p := range reading.Traits {
					tag, ok := rules.NormalizeTrait(rules.Tag{Slug: p.Slug, Polarity: p.Polarity}, "en")
					if !ok || tag.Scope != rules.ScopePermanent || !tag.Valid() {
						t.Errorf("proposal %+v does not survive the engine", p)
					}
					if p.Why == "" {
						t.Errorf("%s has no reason, so nobody can check it", p.Slug)
					}
				}
				// Grounded in the card rather than invented wholesale. Loose on purpose: a
				// reader that picks "stubborn" where a person would pick "hardy" is doing its
				// job. Wholesale disagreement is the failure worth catching.
				var hit bool
				for _, p := range reading.Traits {
					for _, want := range tc.want {
						if strings.Contains(p.Slug, want) {
							hit = true
						}
					}
				}
				if !hit {
					t.Logf("   ^ no expected trait; reading may be ungrounded")
				}
			}
			// The failure this agent's grammar is shaped around: proposing nothing at all.
			if empty > 1 {
				t.Errorf("returned nothing for a full card in %d of 3 runs", empty)
			}
		})
	}
}

// spacedReaderGrammar is ReaderGrammar with a whitespace rule, for the measurement below.
// Not used in production — see the comment on ReaderGrammar.
const spacedReaderGrammar = `root  ::= "{" ws "\"traits\":" ws items "," ws "\"long_term_goal\":" ws goal "," ws "\"short_term_goal\":" ws goal ws "}"
items ::= "[" ws (item (ws "," ws item)*)? ws "]"
item  ::= "{" ws "\"slug\":" ws slug "," ws "\"polarity\":" ws pol "," ws "\"why\":" ws prose ws "}"
slug  ::= "\"" [a-z0-9-]+ "\""
pol   ::= "-1" | "1"
goal  ::= "\"\"" | prose
prose ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""
ws    ::= [ 	
]*`

// Whether the plotcheck lesson reproduces for this agent. It does not.
//
// Every grammar here is compact because whitespace is generated tokens, and the one documented
// exception is the plot checker: measured, a compact grammar made it report zero problems on a
// blatant contradiction three runs out of three, because straight after `[` the cheapest
// continuation is `]`. A proposer has the same shape, so this grammar was written spaced — and
// then this test said the bias never appeared, and that compact proposed slightly MORE. Hence
// ReaderGrammar is compact like the rest. Kept as a calibration run: the exception is a
// measurement, not a principle, and a different model may measure differently.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveReaderGrammar -v
func TestLiveReaderGrammarCompactVersusSpaced(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	card := "How you carry yourself: Keeps working while you talk.\n" +
		"What you hold to: A debt is a debt. Steel does not lie.\n" +
		"Where you came from: Forty years at the anvil, and the forge lost to the guild.\n" +
		"What people see when they look at you: Thick through the shoulders, two fingers short."

	sys := (&Reader{}).systemPrompt(ReaderInput{
		NarrativeLang: "en", Name: "Torvin", Vocabulary: rules.TraitSlugs(), WantShortTerm: true,
	})

	for _, g := range []struct {
		name    string
		grammar string
	}{{"compact (shipped)", ReaderGrammar}, {"spaced", spacedReaderGrammar}} {
		var traits, empty int
		for run := 0; run < 3; run++ {
			out, err := c.Chat(ctx, kobold.ChatRequest{
				Messages: []kobold.Message{
					{Role: kobold.RoleSystem, Content: sys},
					{Role: kobold.RoleUser, Content: card},
				},
				MaxTokens: 450, Temperature: 0.2, Grammar: g.grammar,
			})
			if err != nil {
				t.Fatalf("%s run %d: %v", g.name, run, err)
			}
			var parsed struct {
				Traits []json.RawMessage `json:"traits"`
			}
			_ = json.Unmarshal([]byte(extractJSON(out)), &parsed)
			traits += len(parsed.Traits)
			if len(parsed.Traits) == 0 {
				empty++
			}
		}
		// Reported, not asserted: this is a calibration run, and the number belongs in the
		// grammar's comment rather than in a threshold nobody can justify.
		t.Logf("%-18s %d traits over 3 runs, %d empty", g.name, traits, empty)
	}
}
