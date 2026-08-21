package agents

import (
	"fmt"
	"strings"
	"testing"

	"ipg/internal/rules"
)

func TestParseReadingHappyPath(t *testing.T) {
	raw := `{"traits":[
	  {"slug":"sword-trained","polarity":1,"why":"a lifetime at the practice post"},
	  {"slug":"forge-born","polarity":1,"why":"third generation at the Hollow Forge"}
	],"long_term_goal":"Reclaim his family's forge","short_term_goal":"Find leverage over the guild"}`

	r, err := parseReading(raw, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Traits) != 2 {
		t.Fatalf("traits = %+v", r.Traits)
	}
	// A known trait takes its meaning from the catalog and its label from the language.
	if !r.Traits[0].Known || r.Traits[0].Label != "sword training" {
		t.Errorf("known trait = %+v", r.Traits[0])
	}
	// An invented one keeps the proposed polarity and falls back to the slug for display.
	if r.Traits[1].Known || r.Traits[1].Label != "forge-born" || r.Traits[1].Polarity != 1 {
		t.Errorf("invented trait = %+v", r.Traits[1])
	}
	// The reason is what makes review possible, so it must survive.
	if !strings.Contains(r.Traits[0].Why, "practice post") {
		t.Errorf("why = %q", r.Traits[0].Why)
	}
	if r.LongTermGoal != "Reclaim his family's forge" || r.ShortTermGoal != "Find leverage over the guild" {
		t.Errorf("goals = %q / %q", r.LongTermGoal, r.ShortTermGoal)
	}
}

// The catalog overrules the model on what a known trait means, exactly as it does for
// conditions on the skill check.
func TestReadingTakesPolarityFromTheCatalog(t *testing.T) {
	r, err := parseReading(`{"traits":[{"slug":"cowardly","polarity":1,"why":"runs from every fight"}],`+
		`"long_term_goal":"","short_term_goal":""}`, "es")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Traits) != 1 {
		t.Fatalf("traits = %+v", r.Traits)
	}
	if r.Traits[0].Polarity != -1 {
		t.Errorf("polarity = %d — cowardice is a penalty, whatever the model proposed", r.Traits[0].Polarity)
	}
	if r.Traits[0].Label != "cobarde" {
		t.Errorf("label = %q, want the campaign's language", r.Traits[0].Label)
	}
}

// A description mentioning an old wound invites "wounded". As a permanent tag that could never
// be healed, so it is dropped and the reason recorded.
func TestConditionsAreRejectedAsTraits(t *testing.T) {
	r, err := parseReading(`{"traits":[
	  {"slug":"wounded","polarity":-1,"why":"a scar across his jaw"},
	  {"slug":"exhausted","polarity":-1,"why":"he never sleeps"},
	  {"slug":"lame","polarity":-1,"why":"the leg never set right"}
	],"long_term_goal":"","short_term_goal":""}`, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Traits) != 1 || r.Traits[0].Slug != "lame" {
		t.Fatalf("traits = %+v", r.Traits)
	}
	if len(r.Rejected) != 2 {
		t.Errorf("rejected = %v", r.Rejected)
	}
}

// Measured on the skill check: asked what happens when nothing happens, a model answers
// "none". Asked what a plain description implies, it does the same.
func TestPlaceholdersAreDropped(t *testing.T) {
	r, err := parseReading(`{"traits":[
	  {"slug":"none","polarity":1,"why":"nothing stands out"},
	  {"slug":"ninguno","polarity":-1,"why":"nada"}
	],"long_term_goal":"none","short_term_goal":"ninguno"}`, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Traits) != 0 {
		t.Errorf("traits = %+v", r.Traits)
	}
	if r.LongTermGoal != "" || r.ShortTermGoal != "" {
		t.Errorf("goals = %q / %q — a model saying there is none is not a goal", r.LongTermGoal, r.ShortTermGoal)
	}
}

func TestDuplicatesAndBadPolarityAreDropped(t *testing.T) {
	r, err := parseReading(`{"traits":[
	  {"slug":"Sword-Trained","polarity":1,"why":"trained"},
	  {"slug":"sword-trained","polarity":1,"why":"trained again"},
	  {"slug":"brooding","polarity":0,"why":"an invented trait with no usable polarity"},
	  {"slug":"","polarity":1,"why":"nothing at all"}
	],"long_term_goal":"","short_term_goal":""}`, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Traits) != 1 || r.Traits[0].Slug != "sword-trained" {
		t.Errorf("traits = %+v", r.Traits)
	}
}

// A rich card yields twenty plausible traits, and a review panel of twenty checkboxes is one
// nobody reads — which defeats the point of proposing rather than applying.
func TestProposalsAreCapped(t *testing.T) {
	var items []string
	for i := 0; i < MaxProposals+7; i++ {
		items = append(items, fmt.Sprintf(`{"slug":"trait-%d","polarity":1,"why":"because"}`, i))
	}
	r, err := parseReading(`{"traits":[`+strings.Join(items, ",")+
		`],"long_term_goal":"","short_term_goal":""}`, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Traits) != MaxProposals {
		t.Errorf("traits = %d, want %d", len(r.Traits), MaxProposals)
	}
}

// The grammar can fail silently, so the reply is treated as untrusted text every time.
func TestParseReadingSurvivesUnconstrainedOutput(t *testing.T) {
	body := `{"traits":[{"slug":"quick","polarity":1,"why":"he is never where you swung"}],` +
		`"long_term_goal":"Live long enough to be forgotten","short_term_goal":""}`
	for name, out := range map[string]string{
		"bare":       body,
		"fenced":     "```json\n" + body + "\n```",
		"with prose": "Certainly! Here is the reading: " + body + " Hope that helps.",
	} {
		r, err := parseReading(out, "en")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(r.Traits) != 1 || r.ShortTermGoal != "" {
			t.Errorf("%s: %+v", name, r)
		}
	}
	if _, err := parseReading("I cannot comply with that request.", "en"); err == nil {
		t.Error("prose with no JSON should fail rather than yield an empty reading")
	}
}

func TestReaderPromptCarriesTheCardAndTheRightVocabulary(t *testing.T) {
	sys := (&Reader{}).systemPrompt(ReaderInput{
		NarrativeLang: "es",
		Name:          "Torvin",
		Existing:      []rules.Tag{{Slug: "hot-tempered", Polarity: -1}},
		Vocabulary:    rules.TraitSlugs(),
		WantShortTerm: true,
	})
	for _, want := range []string{"Torvin", "hot-tempered(-1)", "sword-trained", "Spanish", "Do NOT"} {
		if !strings.Contains(sys, want) {
			t.Errorf("prompt missing %q:\n%s", want, sys)
		}
	}

	// Offering the referee's vocabulary here would invite a permanent "wounded". Checked
	// against the vocabulary section alone, because the instructions name conditions on
	// purpose — telling the model what NOT to propose is half of what the prompt is for.
	vocab := sys[strings.Index(sys, "## Known trait slugs"):]
	if i := strings.Index(vocab, "\n\n"); i >= 0 {
		vocab = vocab[:i]
	}
	for _, condition := range []string{"wounded", "flanking", "off-balance"} {
		if strings.Contains(vocab, condition) {
			t.Errorf("the condition catalog leaked into the reader's vocabulary: %q\n%s", condition, vocab)
		}
	}

	// The player has a long-term drive and nothing else.
	pc := (&Reader{}).systemPrompt(ReaderInput{Name: "Trancos", WantShortTerm: false})
	if !strings.Contains(pc, `Leave "short_term_goal" as ""`) {
		t.Errorf("the player's prompt still asks for a short-term goal:\n%s", pc)
	}
}

func TestEmptyCardStillAsksSomething(t *testing.T) {
	if got := (ReaderInput{}).userMessage(); !strings.Contains(got, "nothing has been written") {
		t.Errorf("userMessage = %q", got)
	}
}
