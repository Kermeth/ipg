package agents

import (
	"strings"
	"testing"

	"ipg/internal/rules"
)

// body renders the wire shape, so a test says what the model said rather than how JSON is spelled.
func body(persona string, hard, waysIn []string, weakness, how string) string {
	entry := func(slug string) string {
		return `{"slug":"` + slug + `","why":"because"}`
	}
	list := func(slugs []string) string {
		parts := make([]string, 0, len(slugs))
		for _, s := range slugs {
			parts = append(parts, entry(s))
		}
		return "[" + strings.Join(parts, ",") + "]"
	}
	return `{"persona":"` + persona + `","hard":` + list(hard) +
		`,"ways_in":` + list(waysIn) +
		`,"weakness":"` + weakness + `","how":"` + how + `"}`
}

// The happy path, and the shape the whole feature rests on: two arrays on the wire arriving as
// ONE list with both signs, because a target's tags invert and that is what makes a positive
// trait an obstacle and a negative one a way in.
func TestParseAdversaryReadsABody(t *testing.T) {
	out := body("A coiled thing the length of a barge",
		[]string{"thick-hided", "huge"}, []string{"cold-blooded"},
		"cold-blooded", "Draw it into the frost above the waterline")

	a, err := parseAdversary(out, "en")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !strings.HasPrefix(a.Persona, "A coiled thing") {
		t.Errorf("persona = %q", a.Persona)
	}
	if len(a.Traits) != 3 {
		t.Fatalf("got %d traits, want 3", len(a.Traits))
	}
	if a.Weakness != "cold-blooded" {
		t.Errorf("weakness = %q", a.Weakness)
	}
	if a.How == "" {
		t.Error("no how: the weakness is a mechanic with no advice attached")
	}
	// The catalog supplies polarity and label; the model now supplies neither, polarity having
	// left the wire shape entirely when the arrays split.
	for _, tr := range a.Traits {
		if !tr.Known {
			t.Errorf("%s came back unknown, but it is in the trait catalog", tr.Slug)
		}
		if tr.Label == "" {
			t.Errorf("%s has no label", tr.Slug)
		}
	}
	if len(a.Strengths()) != 2 || len(a.Weaknesses()) != 1 {
		t.Errorf("split = %d strengths, %d weaknesses", len(a.Strengths()), len(a.Weaknesses()))
	}
	// The label is LOCALIZED from the catalog rather than echoed from the model — the English
	// label of several of these is the slug itself, so Spanish is where that shows.
	es, err := parseAdversary(out, "es")
	if err != nil {
		t.Fatalf("parse es: %v", err)
	}
	if es.Traits[0].Label != "de piel gruesa" {
		t.Errorf("es label = %q, want the catalog's", es.Traits[0].Label)
	}
}

// The refusal this agent exists for, now reachable only through the grammar's back door.
//
// A thing whose every trait is positive gets strictly HARDER to touch with each one, because a
// target's tags invert — an ending rather than an opponent. The GRAMMAR is the real defence
// (`softs` requires an entry), so what is left for Go is the residue: a ways_in array whose only
// member is a condition, a placeholder, or a catalog slug whose real polarity is positive.
func TestParseAdversaryRefusesAThingWithNoWayIn(t *testing.T) {
	for _, tc := range []struct {
		name   string
		waysIn []string
	}{
		{"empty", nil},
		// A condition, which NormalizeTrait refuses: a permanent "wounded" could never heal.
		{"a condition", []string{"wounded"}},
		{"a placeholder", []string{"none"}},
		// The catalog overrules the array: `strong` filed under ways_in is still +1, so this
		// body has no way in whatever heading the model wrote it under.
		{"a positive slug in the wrong array", []string{"strong"}},
	} {
		out := body("It cannot be reasoned with", []string{"thick-hided", "huge"}, tc.waysIn, "", "")
		if _, err := parseAdversary(out, "en"); err == nil {
			t.Errorf("%s: an unbeatable thing was accepted", tc.name)
		}
	}
}

// A body with no description leaves the arrival exactly as thin as it was before this agent
// existed, which is the reported complaint. Refused too.
func TestParseAdversaryRefusesAnEmptyPersona(t *testing.T) {
	out := body("", []string{"huge"}, []string{"frail"}, "frail", "push it over")
	if _, err := parseAdversary(out, "en"); err == nil {
		t.Fatal("a body with no description was accepted")
	}
}

// A weakness naming a slug that is not a way in is REPAIRED rather than refused, and the
// asymmetry with the two tests above is deliberate: falling back costs a line of prose that
// names the wrong trait, while a retry costs a whole generation on a scene close.
func TestParseAdversaryRepairsAWeaknessThatNamesNothing(t *testing.T) {
	for _, weakness := range []string{
		"",            // the model left it blank
		"greedy",      // a slug it never proposed
		"thick-hided", // one of its own, but a STRENGTH
	} {
		out := body("A warlord under a serpent banner",
			[]string{"thick-hided"}, []string{"overconfident", "lair-bound"},
			weakness, "goad him")

		a, err := parseAdversary(out, "en")
		if err != nil {
			t.Fatalf("weakness %q: %v", weakness, err)
		}
		if a.Weakness != "overconfident" {
			t.Errorf("weakness %q repaired to %q, want the first way in", weakness, a.Weakness)
		}
		if len(a.Rejected) == 0 {
			t.Errorf("weakness %q was repaired silently", weakness)
		}
		// And the repaired one leads Weaknesses(), which is what the panel and the prompt read.
		if got := a.Weaknesses(); len(got) != 2 || got[0].Slug != "overconfident" {
			t.Errorf("weaknesses = %v, want the weakness first", got)
		}
	}
}

// NormalizeTrait's refusal, reached from here. Asked what makes a monster dangerous a model
// reaches for "armoured", which is a CONDITION — something a thing can be put into and out of —
// and as a permanent tag it could never be removed.
func TestParseAdversaryRefusesConditionsAsTraits(t *testing.T) {
	out := body("A serpent lord in river mail",
		[]string{"armoured", "huge"}, []string{"wounded", "light-blind"},
		"light-blind", "open the shutters")

	a, err := parseAdversary(out, "en")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	for _, tr := range a.Traits {
		if tr.Slug == "armoured" || tr.Slug == "wounded" {
			t.Errorf("%q was accepted as a permanent trait", tr.Slug)
		}
	}
	if len(a.Traits) != 2 {
		t.Fatalf("got %d traits, want the two that are traits", len(a.Traits))
	}
	if len(a.Rejected) != 2 {
		t.Errorf("rejected = %v, want both conditions named", a.Rejected)
	}
}

// The caps are PER ARRAY, and this is the case that decides it.
//
// A single cap over the total, applied to a body that led with seven strengths, would drop every
// way in — silently rebuilding the exact unbeatable thing the grammar was rewritten to make
// unemittable. Capping each side separately means the way in cannot be crowded out.
func TestParseAdversaryCapsEachSideSeparately(t *testing.T) {
	out := body("Everything at once",
		[]string{"huge", "thick-hided", "tireless", "terrifying", "ancient", "venomous", "well-guarded"},
		[]string{"unwieldy", "overconfident", "lair-bound"},
		"unwieldy", "get behind it")

	a, err := parseAdversary(out, "en")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(a.Strengths()) != MaxAdversaryStrengths {
		t.Errorf("got %d strengths, want the cap of %d", len(a.Strengths()), MaxAdversaryStrengths)
	}
	if len(a.Weaknesses()) != MaxAdversaryWaysIn {
		t.Errorf("got %d ways in, want the cap of %d", len(a.Weaknesses()), MaxAdversaryWaysIn)
	}
	if len(a.Traits) != MaxAdversaryTraits {
		t.Errorf("got %d traits, want %d", len(a.Traits), MaxAdversaryTraits)
	}
}

// isPlaceholderSlug reached from here, for the reason the reader documents: asked what a thing
// is when it has nothing to say, a model answers "none".
func TestParseAdversaryDropsPlaceholderSlugs(t *testing.T) {
	out := body("A rising flood",
		[]string{"none", "tireless"}, []string{"unwieldy"}, "unwieldy", "be uphill")

	a, err := parseAdversary(out, "en")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	for _, tr := range a.Traits {
		if tr.Slug == "none" {
			t.Error("a placeholder became a permanent trait")
		}
	}
}

// The grammar is untrusted whatever it says, so a truncated reply has to survive: KoboldCpp
// discards a grammar it cannot parse and generates completely unconstrained, with no error.
//
// `ways_in` sits ahead of `weakness` and `how` in the root rule for exactly this: the one thing
// that must survive a cut-off answer is written early, so a body truncated in its last field is
// still a body with a way into it.
func TestParseAdversarySurvivesTruncation(t *testing.T) {
	out := `{"persona":"A coiled thing.","hard":[{"slug":"huge","why":"vast"}],` +
		`"ways_in":[{"slug":"cold-blooded","why":"it winters deep"}],` +
		`"weakness":"cold-blooded","how":"lead it into the fro`

	a, err := parseAdversary(out, "en")
	if err != nil {
		t.Fatalf("closeJSON did not rescue a truncated body: %v", err)
	}
	if a.Weakness != "cold-blooded" {
		t.Errorf("weakness = %q", a.Weakness)
	}
}

// Nonsense is refused rather than half-read.
func TestParseAdversaryRefusesJunk(t *testing.T) {
	if _, err := parseAdversary("the serpent lord is very strong", "en"); err == nil {
		t.Fatal("prose was accepted as a body")
	}
}

// The grammar is what makes "no way in" unemittable, so its shape is worth pinning.
//
// Measured, and this is the guard on that measurement: with the ways_in array optional, a real
// 26B Q4 produced a monster with nothing but strengths in 3 of 6 runs and failed to correct it
// when shown its own output. Restoring the `?` would put that back with every other Go test in
// this file still passing.
func TestAdversaryGrammarRequiresAWayIn(t *testing.T) {
	if !strings.Contains(AdversaryGrammar, `softs ::= "[" item ("," item)* "]"`) {
		t.Fatalf("the ways_in array no longer requires an entry:\n%s", AdversaryGrammar)
	}
	if strings.Contains(AdversaryGrammar, `(item ("," item)*)?`) {
		t.Error("an optional array came back; a body with no way in is emittable again")
	}
	// Polarity left the wire shape when the arrays split. A `pol` rule coming back would mean
	// the model choosing signs again, which is what the catalog is for.
	if strings.Contains(AdversaryGrammar, "pol ") {
		t.Error("polarity is back in the grammar; the array is supposed to carry the sign")
	}
}

// The prompt has to carry the vocabulary, the world and who the thing is coming for, or the
// pass invents a monster with no bearing on the campaign it is in.
func TestAdversaryPromptCarriesItsInputs(t *testing.T) {
	in := AdversaryInput{
		NarrativeLang: "es",
		Name:          "Serpent Lord",
		Detail:        "It takes the delta villages one by one.",
		Canon:         "There is no magic in the world.",
		PlayerName:    "Sera Vane",
		Vocabulary:    []string{"thick-hided", "cold-blooded"},
	}
	prompt := (&Adversarist{}).systemPrompt(in)
	for _, want := range []string{
		"There is no magic in the world.", "thick-hided", "cold-blooded", "Sera Vane", "Spanish",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("system prompt is missing %q", want)
		}
	}
	user := in.userMessage()
	for _, want := range []string{"Serpent Lord", "delta villages"} {
		if !strings.Contains(user, want) {
			t.Errorf("user message is missing %q", want)
		}
	}
}

// The caps bound the TOTAL even when the catalog re-sorts what the model filed where.
//
// Measured live and worth pinning, because it looks like a cap being ignored: a body came back
// with three ways in against MaxAdversaryWaysIn's two. The cause is the inversion the parse
// documents — `slow` written under "hard" is still -1 in the catalog, so it is taken against the
// STRENGTH budget and lands among the negatives. The caps limit how many entries are read from
// each array, and the catalog then decides each one's sign, so the resulting split can differ
// from 4-and-2.
//
// That is harmless and the asymmetry is why: re-sorting can only ever make a thing EASIER to
// beat, never harder, which is the opposite of the failure this agent guards. What must hold is
// what is asserted here — the total stays inside MaxAdversaryTraits, so a body cannot quietly
// become a sheet full of tags.
func TestParseAdversaryBoundsTheTotalWhenTheCatalogResorts(t *testing.T) {
	// Four negatives filed as strengths, plus two real ways in.
	out := body("Everything misfiled",
		[]string{"slow", "frail", "lame", "cowardly"},
		[]string{"unwieldy", "lair-bound"},
		"unwieldy", "get behind it")

	a, err := parseAdversary(out, "en")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(a.Traits) > MaxAdversaryTraits {
		t.Errorf("got %d traits, over the cap of %d", len(a.Traits), MaxAdversaryTraits)
	}
	// The catalog wins on every one of them, so a misfiled slug is negative here.
	for _, tr := range a.Traits {
		if c, ok := rules.CanonicalTrait(tr.Slug); ok && tr.Polarity != c.Polarity {
			t.Errorf("%s came back %+d, catalog says %+d", tr.Slug, tr.Polarity, c.Polarity)
		}
	}
	// And the real ways in are not crowded out, which is what the per-array budget buys.
	if !isWeakness(a.Traits, "unwieldy") {
		t.Error("the way in was crowded out by misfiled strengths")
	}
}
