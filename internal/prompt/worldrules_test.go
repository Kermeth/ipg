package prompt

import (
	"slices"
	"strings"
	"testing"

	"ipg/internal/preset"
)

func TestRuleLines(t *testing.T) {
	got := RuleLines(" - Only a Dragonlance kills a dragon.\r\n\n•  The dead stay dead.\n*\n-3 degrees is mild here.")
	want := []string{"Only a Dragonlance kills a dragon.", "The dead stay dead.", "-3 degrees is mild here."}
	if !slices.Equal(got, want) {
		t.Errorf("rules = %q", got)
	}
}

// The rules go after the history whatever the preset has on, and a world without any adds
// nothing.
func TestWorldRulesFollowTheHistory(t *testing.T) {
	in := Input{
		Preset: preset.Default(), WorldName: "Krynn", WorldRules: "Only a Dragonlance kills a dragon.",
		Speaker: Character{ID: "m", Name: "Mira"}, Player: Character{ID: "a", Name: "Aria"},
		Present: []Character{{ID: "m", Name: "Mira"}},
		History: []Line{{SpeakerID: "a", Name: "Aria", Role: LinePlayer, Content: "I stab the dragon."}},
	}
	text := func(in Input) string {
		var b strings.Builder
		for _, m := range Build(in).Messages {
			b.WriteString(m.Content + "\n")
		}
		return b.String()
	}
	check := func(label string, in Input) {
		t.Helper()
		s := text(in)
		rule, line := strings.Index(s, "Only a Dragonlance"), strings.Index(s, "I stab the dragon.")
		if rule < 0 || line < 0 || rule < line {
			t.Errorf("%s: rule at %d, history at %d", label, rule, line)
		}
	}
	check("default", in)
	off := in
	off.Preset.Prompts = slices.Clone(in.Preset.Prompts)
	for i := range off.Preset.Prompts {
		if off.Preset.Prompts[i].Identifier != preset.MarkerChatHistory {
			off.Preset.Prompts[i].Enabled = false
		}
	}
	check("every block off", off)
	if !slices.ContainsFunc(Build(in).Blocks, func(b BlockCost) bool { return b.Identifier == BlockWorldRules && b.Tokens > 0 }) {
		t.Error("the preview does not show what the rules cost")
	}
	in.WorldRules = " \n - \n"
	if s := text(in); strings.Contains(s, "Rules of this world") {
		t.Error("no rules, yet the prompt has the block")
	}
}

func TestStructuredCallsCarryTheRules(t *testing.T) {
	const rule = "Only a Dragonlance kills a dragon."
	calls := map[string]string{}
	add := func(name, user string) { calls[name] = user }
	m, _ := BuildMeanwhile(MeanwhileInput{WorldRules: rule, PlayerName: "Aria"})
	add("meanwhile", m[1].Content)
	m, _ = BuildSceneCards(SceneCardsInput{WorldRules: rule, PlayerName: "Aria"})
	add("scene cards", m[1].Content)
	m, _ = BuildSceneWish(SceneCardsInput{WorldRules: rule, PlayerName: "Aria"})
	add("scene wish", m[1].Content)
	m, _ = BuildConceive(ConceiveInput{WorldRules: rule, PlayerName: "Aria"})
	add("conceive", m[1].Content)
	m, _ = BuildDraft(DraftInput{WorldRules: rule, PlayerName: "Aria", Who: "the farmer"})
	add("draft", m[1].Content)
	for name, user := range calls {
		if !strings.Contains(user, rule) {
			t.Errorf("%s lacks the rules:\n%s", name, user)
		}
	}
}
