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
// invent one.
func TestResolvedOutcomeIsIncludedWhenPresent(t *testing.T) {
	in := sampleInput()
	in.Outcome = "2d6=8 +sword-training = 9 -> PARTIAL. The bandit gains wounded."

	sys := NewNarrator(nil).systemPrompt(in)
	if !strings.Contains(sys, "PARTIAL") || !strings.Contains(sys, "## Resolved outcome to describe") {
		t.Errorf("outcome not carried into the prompt:\n%s", sys)
	}
	if !strings.Contains(sys, "Never invent dice results") {
		t.Error("the prompt must forbid inventing dice")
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
