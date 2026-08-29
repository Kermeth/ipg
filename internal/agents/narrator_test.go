package agents

import (
	"strings"
	"testing"

	"ipg/internal/kobold"
	"ipg/internal/rules"
)

func sampleInput() NarratorInput {
	return NarratorInput{
		NarrativeLang: "es",
		Canon:         "- [law] Magic is chaotic",
		Brief:         "A kingdom rots from its capital outward.",
		CharacterName: "Aria",
		Persona:       "A disgraced knight.",
		Tags: []rules.Tag{
			{Slug: "sword-training", Label: "adiestramiento", Polarity: 1},
			{Slug: "exhausted", Label: "agotada", Polarity: -1},
		},
		History: []Exchange{
			{Role: "player", Content: "I push open the door."},
			{Role: "narrator", Content: "The hinges shriek."},
		},
		PlayerInput: "I draw my sword.",
	}
}

// promptText is everything that actually reaches the model, in order.
//
// The assertions below used to read systemPrompt, which stopped being the whole prompt when the
// per-beat blocks moved onto the player's message (see beatTrailer). Reading the assembled
// messages is what they meant all along: a block that reaches the model is a block that reaches
// the model, and a test that cannot tell "moved" from "dropped" is not guarding anything.
func promptText(msgs []kobold.Message) string {
	parts := make([]string, 0, len(msgs))
	for _, m := range msgs {
		parts = append(parts, m.Content)
	}
	return strings.Join(parts, "\n\n")
}

// Roles must map to real chat roles rather than one flattened blob, because that is what
// lets KoboldCpp apply the model's own chat template — the difference between a usable
// reply and an empty string on an instruct model.
func TestMessagesUseRealChatRoles(t *testing.T) {
	msgs := NewNarrator(nil).messages(sampleInput())

	if len(msgs) != 4 {
		t.Fatalf("got %d messages, want system + 2 history + input", len(msgs))
	}
	if msgs[0].Role != kobold.RoleSystem {
		t.Errorf("first message role %q", msgs[0].Role)
	}
	if msgs[1].Role != kobold.RoleUser || msgs[1].Content != "I push open the door." {
		t.Errorf("player history mapped wrongly: %+v", msgs[1])
	}
	if msgs[2].Role != kobold.RoleAssistant || msgs[2].Content != "The hinges shriek." {
		t.Errorf("narrator history mapped wrongly: %+v", msgs[2])
	}
	last := msgs[len(msgs)-1]
	if last.Role != kobold.RoleUser || last.Content != "I draw my sword." {
		t.Errorf("player input must come last: %+v", last)
	}
}

func TestSystemPromptCarriesTheWorld(t *testing.T) {
	sys := NewNarrator(nil).systemPrompt(sampleInput())

	for _, want := range []string{
		"Narrator",                        // role
		"Magic is chaotic",                // canon
		"A kingdom rots from its capital", // brief
		"Aria",                            // character
		"A disgraced knight",              // persona
		"+adiestramiento",                 // positive tag, localized label
		"-agotada",                        // negative tag
	} {
		if !strings.Contains(sys, want) {
			t.Errorf("system prompt missing %q:\n%s", want, sys)
		}
	}
}

// Prompts are authored in English whatever the campaign language, because small quantized
// models follow English instructions best; only the OUTPUT language is directed.
func TestPromptIsEnglishAndDirectsOutputLanguage(t *testing.T) {
	sys := NewNarrator(nil).systemPrompt(sampleInput())

	if !strings.Contains(sys, "Write your reply in Spanish") {
		t.Errorf("no language directive:\n%s", sys)
	}
	if !strings.Contains(sys, "You are the Narrator") {
		t.Error("instructions should be English regardless of narrative language")
	}

	// The directive belongs at the end, where a small model weights it most.
	idx := strings.Index(sys, "Write your reply in")
	if idx < len(sys)-120 {
		// Allow the sentence itself plus a little slack.
		t.Errorf("language directive is not near the end (at %d of %d)", idx, len(sys))
	}
}

func TestEnglishIsTheDefaultLanguage(t *testing.T) {
	in := sampleInput()
	in.NarrativeLang = ""
	if !strings.Contains(NewNarrator(nil).systemPrompt(in), "in English") {
		t.Error("an unknown language code should fall back to English")
	}
	if got := LanguageName("fr"); got != "English" {
		t.Errorf("LanguageName(fr) = %q; unsupported codes fall back", got)
	}
}

// Empty sections must be omitted entirely: an empty heading wastes context and invites the
// model to invent content to fill it.
func TestEmptySectionsAreOmitted(t *testing.T) {
	in := NarratorInput{NarrativeLang: "en", PlayerInput: "I wait."}
	sys := NewNarrator(nil).systemPrompt(in)

	for _, absent := range []string{"## World", "## Campaign", "## Currently affecting them", "## Resolved outcome"} {
		if strings.Contains(sys, absent) {
			t.Errorf("empty section %q was rendered:\n%s", absent, sys)
		}
	}
	if !strings.Contains(sys, "You are the Narrator") {
		t.Error("the role must always be present")
	}
}

// From M5 the Narrator is handed an already-resolved roll and must describe it rather than
// invent one. The arithmetic still travels; what changed is that the VERDICT now travels
// beside it in words, because measured against a real model the arithmetic alone was not read
// — a MISS came back narrated as a landed hit three times in four.
func TestResolvedOutcomeIsIncludedWhenPresent(t *testing.T) {
	in := sampleInput()
	in.Outcome = "2d6=8 +sword-training = 9 -> PARTIAL"
	in.Band = "PARTIAL"

	sys := promptText(NewNarrator(nil).messages(in))
	if !strings.Contains(sys, "2d6=8 +sword-training = 9") {
		t.Errorf("the arithmetic was not carried into the prompt:\n%s", sys)
	}
	if !strings.Contains(sys, "## What the dice already decided") {
		t.Errorf("the outcome section is missing:\n%s", sys)
	}
	// The band as a sentence, not as a token at the end of a sum.
	if !strings.Contains(sys, "HALF worked") {
		t.Errorf("the band did not reach the prompt in words:\n%s", sys)
	}
	if !strings.Contains(sys, "already been decided for you") {
		t.Error("the prompt must forbid deciding the outcome")
	}
}

// A roll with no band — every turn recorded before OutcomeBlock existed, read back by Retry
// out of a pre-migration-010 row with no stored Detail — degrades to the arithmetic alone
// rather than to an empty section or a sentence about nothing.
func TestAnUnknownBandFallsBackToTheArithmetic(t *testing.T) {
	got := OutcomeBlock("", "2d6=8 = 8 -> PARTIAL", "Aria", "the bandit")
	if got != "2d6=8 = 8 -> PARTIAL" {
		t.Errorf("OutcomeBlock with no band = %q", got)
	}
	if OutcomeBlock("", "", "Aria", "") != "" {
		t.Error("an empty roll produced a section")
	}
}

// A miss names who did NOT take anything, when there is somebody to name. Every failure left
// at twelve runs was a paragraph where blood appeared and the sentence never settled whose it
// was, so the target's name is what closes it.
func TestAMissNamesWhoWasSpared(t *testing.T) {
	withTarget := OutcomeBlock("MISS", "2d6=5 = 5 -> MISS", "Aria", "the bandit")
	if !strings.Contains(withTarget, "the bandit is not hurt, moved or swayed") {
		t.Errorf("the miss did not spare the target by name:\n%s", withTarget)
	}
	// An action on nobody in particular — forcing a door — has no one to spare, and must not
	// acquire a dangling sentence about it.
	alone := OutcomeBlock("MISS", "2d6=5 = 5 -> MISS", "Aria", "")
	if strings.Contains(alone, "is not hurt") {
		t.Errorf("an action on nobody named somebody:\n%s", alone)
	}
	if !strings.Contains(alone, "did NOT work") {
		t.Errorf("the verdict was lost with the target:\n%s", alone)
	}
}

func TestNarratorHasSaneDefaults(t *testing.T) {
	n := NewNarrator(nil)
	// A runaway reply is the difference between a responsive turn and an abandoned one.
	if n.MaxTokens <= 0 || n.MaxTokens > 600 {
		t.Errorf("MaxTokens = %d", n.MaxTokens)
	}
	// Prose wants warmth; structured agents will use much lower temperatures.
	if n.Temperature < 0.5 || n.Temperature > 1.2 {
		t.Errorf("Temperature = %v", n.Temperature)
	}
}

// The card has to be used, not merely carried. Assembly is asserted here, where the prompt is
// built; the service test asserts the wiring that fills these fields.
func TestPlayerCardAndGoalReachThePrompt(t *testing.T) {
	in := NarratorInput{
		CharacterName: "Trancos",
		Persona:       "A ranger with a debt.",
		CardBlock:     "Appearance: Grey at the temples.\nManner: Watches the door.",
		LongTermGoal:  "Clear his name",
		PlayerInput:   "I push through the crowd.",
	}
	sys := (&Narrator{}).systemPrompt(in)

	for _, want := range []string{"Grey at the temples", "Watches the door", "Clear his name"} {
		if !strings.Contains(sys, want) {
			t.Errorf("prompt missing %q:\n%s", want, sys)
		}
	}
	// All of it under the one heading the player character already had. A "## Appearance" of
	// its own is an instruction to describe appearance every turn, and each extra section
	// pushes the format and language directives further from the end, where a small model
	// weights them most.
	if strings.Contains(sys, "## Appearance") || strings.Contains(sys, "## Card") {
		t.Errorf("the card grew its own section:\n%s", sys)
	}
	// The goal is phrased as a want, never as a next move.
	if !strings.Contains(sys, "Trancos is ultimately after") {
		t.Errorf("the goal is not attributed to the player by name:\n%s", sys)
	}
	// The directive still trails everything.
	if !strings.HasSuffix(strings.TrimSpace(sys), languageDirective("en")) {
		t.Error("the language directive is no longer last")
	}
}

// The opening agent gets the same treatment, and needs it most: with no transcript yet, the
// goal is the only thing a new scene can be aimed at.
func TestOpeningCarriesTheCardAndGoal(t *testing.T) {
	sys := (&Narrator{}).openingPrompt(OpeningInput{
		CharacterName: "Trancos",
		CardBlock:     "Manner: Watches the door.",
		LongTermGoal:  "Clear his name",
	})
	for _, want := range []string{"Watches the door", "Clear his name"} {
		if !strings.Contains(sys, want) {
			t.Errorf("opening prompt missing %q:\n%s", want, sys)
		}
	}
}

// The Narrator could not push because it did not know what anyone wanted. It now does — but
// a list of goals with no framing gets REPORTED ("Sera still wants the ledger"), which is a
// status update rather than a scene, so the instruction to spend them travels with the list.
func TestPressuresReachTheNarratorAsSomethingToSpend(t *testing.T) {
	in := sampleInput()
	in.Pressures = "Sera Vane — wants the ledger back; distrusts Aria."
	sys := (&Narrator{}).systemPrompt(in)

	if !strings.Contains(sys, "## What the people here want") {
		t.Fatalf("no pressure section:\n%s", sys)
	}
	if !strings.Contains(sys, "Sera Vane — wants the ledger back") {
		t.Errorf("the line itself did not survive:\n%s", sys)
	}
	if !strings.Contains(sys, "press Aria") {
		t.Errorf("the block was handed over without being aimed at anyone:\n%s", sys)
	}
	// Everyone except the player may still speak, and the guard against monologuing must not
	// read as a ban on dialogue.
	if !strings.Contains(sys, silenceRule("Aria")) {
		t.Error("the silence rule was displaced")
	}
	// Both directives still trail the whole prompt, which is where a small model weights them.
	if !strings.HasSuffix(strings.TrimSpace(sys), languageDirective(in.NarrativeLang)) {
		t.Error("the language directive is no longer last")
	}
	if strings.Index(sys, "## What the people here want") > strings.Index(sys, ProseFormatNarration) {
		t.Error("the pressure block was inserted after the format directive")
	}
}

// An empty block must leave no heading behind: an empty section is an invitation to invent
// content to fill it, which here means inventing people who are not in the scene.
func TestNoPressuresMeansNoSection(t *testing.T) {
	in := sampleInput()
	in.Pressures = "   "
	if sys := (&Narrator{}).systemPrompt(in); strings.Contains(sys, "What the people here want") {
		t.Errorf("empty pressure section rendered:\n%s", sys)
	}
}

// The framing is what stops a list being reported back rather than used — the pressure block's
// finding, and the reason GearBlock is not just strings.Join.
func TestGearBlockSaysWhatToDoWithTheList(t *testing.T) {
	got := GearBlock("Kess", []CarriedItem{
		{Name: "a good wool coat"},
	})
	if !strings.Contains(got, "a good wool coat") {
		t.Errorf("the coat is missing:\n%s", got)
	}
	if !strings.Contains(got, "do not take stock of them") {
		t.Errorf("no framing, so the list will be reported back:\n%s", got)
	}
	// Nothing is wrong with the coat, so the paragraph about broken things is absent: a
	// standing warning about damage on every turn is noise on the prompt that has least room.
	if strings.Contains(got, "repairs it") {
		t.Errorf("an undamaged inventory carried the damage line:\n%s", got)
	}
}

// A state has to say outright that the thing fails. Told only "reach for these", a model
// reaches for them — using things is what the list is for.
func TestGearBlockSaysABrokenThingDoesNotWork(t *testing.T) {
	got := GearBlock("Kess", []CarriedItem{
		{Name: "a set of thin lockpicks", States: []rules.Tag{{Slug: "broken", Label: "broken"}}},
	})
	if !strings.Contains(got, "broken") {
		t.Errorf("the state went unmentioned:\n%s", got)
	}
	if !strings.Contains(got, "does not work as it should") {
		t.Errorf("nothing says the picks fail, so the beat will have them working:\n%s", got)
	}
	// Named, because a pronoun collides with the "you" of the instructions — the rule every
	// prompt in this package follows.
	if !strings.Contains(got, "Kess knows it") {
		t.Errorf("the player is not named:\n%s", got)
	}
}

// Carrying nothing must leave this prompt exactly as it was before items existed.
func TestGearBlockIsEmptyWhenNothingIsCarried(t *testing.T) {
	if got := GearBlock("Kess", nil); got != "" {
		t.Errorf("an empty inventory produced %q", got)
	}
	if got := GearBlock("Kess", []CarriedItem{{Name: "  "}}); got != "" {
		t.Errorf("a nameless item produced %q", got)
	}
}
