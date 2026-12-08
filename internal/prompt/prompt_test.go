package prompt

import (
	"strings"
	"testing"

	"ipg/internal/llm"
	"ipg/internal/preset"
)

func baseInput() Input {
	torvin := Character{ID: "chr_t", Name: "Torvin", Description: "{{char}} is a greying smith who distrusts {{user}}.",
		Personality: "brusque", Scenario: "A smoky forge", MesExample: "<START>\n{{user}}: hi\n{{char}}: Hm."}
	sera := Character{ID: "chr_s", Name: "Sera", Description: "A guild clerk. She keeps ledgers."}
	return Input{
		Preset:           preset.Default(),
		WorldName:        "Saltmarsh",
		WorldDescription: "A drowned port.",
		Speaker:          torvin,
		Player:           Character{ID: "chr_p", Name: "Aria", Description: "A courier."},
		Present:          []Character{torvin, sera},
		History: []Line{
			{SpeakerID: "chr_p", Name: "Aria", Role: LinePlayer, Content: "Can you mend this?"},
			{SpeakerID: "chr_t", Name: "Torvin", Role: LineCharacter, Content: "Maybe."},
			{SpeakerID: "chr_s", Name: "Sera", Role: LineCharacter, Content: "He can."},
			{Role: LineNarrator, Content: "The forge hisses."},
			{SpeakerID: "chr_p", Name: "Aria", Role: LinePlayer, Content: "Please?"},
		},
	}
}

func joined(msgs []llm.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString("[" + m.Role + "] " + m.Content + "\n")
	}
	return b.String()
}

func TestBuildExpandsMacrosAndPlacesMarkers(t *testing.T) {
	out := Build(baseInput())
	all := joined(out.Messages)
	for _, want := range []string{
		"You are Torvin in an ongoing",
		"Torvin is a greying smith who distrusts Aria.",
		"Torvin's personality: brusque",
		"Scenario: A smoky forge",
		"About Aria: A courier.",
		"The world, Saltmarsh: A drowned port.",
		"- Sera: A guild clerk.",
		"Example dialogue",
		`Aria: "hi"`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if strings.Contains(all, "{{") {
		t.Errorf("unexpanded macro:\n%s", all)
	}
	// The speaker does not list themself as present.
	if strings.Contains(all, "- Torvin") {
		t.Errorf("speaker listed in the present cast:\n%s", all)
	}
}

func TestHistoryRolesFollowTheSpeaker(t *testing.T) {
	out := Build(baseInput())
	var roles []string
	for _, m := range out.Messages {
		roles = append(roles, m.Role)
	}
	// system (squashed) / user Aria / assistant Torvin / user (Sera + narrator + Aria + reminder? no: reminder is system)
	got := joined(out.Messages)
	if !strings.Contains(got, "[assistant] Maybe.") {
		t.Errorf("own line not assistant:\n%s", got)
	}
	if !strings.Contains(got, "Sera: He can.") || !strings.Contains(got, "Narrator: The forge hisses.") {
		t.Errorf("others not prefixed:\n%s", got)
	}
	// Adjacent same-role messages are squashed, so roles alternate.
	for i := 1; i < len(roles); i++ {
		if roles[i] == roles[i-1] {
			t.Errorf("adjacent %s messages at %d:\n%s", roles[i], i, got)
		}
	}
	// The post-history reminder is injected at depth 0: after the last history line.
	last := out.Messages[len(out.Messages)-1]
	if last.Role != llm.RoleSystem || !strings.Contains(last.Content, "Reply as Torvin only") {
		t.Errorf("last message = %+v", last)
	}
}

func TestNarratorOwnsNarration(t *testing.T) {
	in := baseInput()
	in.Speaker = Narrator()
	in.Narrating = true
	out := Build(in)
	got := joined(out.Messages)
	if !strings.Contains(got, "[assistant] The forge hisses.") {
		t.Errorf("narration not the narrator's own:\n%s", got)
	}
	if !strings.Contains(got, "Torvin: Maybe.") {
		t.Errorf("character line not prefixed for the narrator:\n%s", got)
	}
	for _, n := range out.Others {
		if n == NarratorName {
			t.Error("the narrator is told not to write for itself")
		}
	}
}

func TestStopsAndOthersPutThePlayerFirst(t *testing.T) {
	out := Build(baseInput())
	if len(out.Stop) == 0 || out.Stop[0] != "\nAria:" {
		t.Errorf("stop = %q", out.Stop)
	}
	want := []string{"Aria", "Sera", NarratorName}
	if strings.Join(out.Others, ",") != strings.Join(want, ",") {
		t.Errorf("others = %v, want %v", out.Others, want)
	}
}

func TestHistoryIsTrimmedOldestFirstUnderBudget(t *testing.T) {
	in := baseInput()
	in.History = nil
	for i := 0; i < 200; i++ {
		in.History = append(in.History, Line{SpeakerID: "chr_p", Name: "Aria", Role: LinePlayer,
			Content: strings.Repeat("word ", 20) + string(rune('a'+i%26))})
	}
	in.ContextSize = 2000
	in.MaxTokens = 300
	out := Build(in)
	if out.HistoryDropped == 0 || out.HistoryUsed == 0 {
		t.Fatalf("used=%d dropped=%d", out.HistoryUsed, out.HistoryDropped)
	}
	if out.Tokens > in.ContextSize-in.MaxTokens {
		t.Errorf("prompt %d tokens exceeds room %d", out.Tokens, in.ContextSize-in.MaxTokens)
	}
	// The newest line always survives.
	if !strings.Contains(joined(out.Messages), in.History[199].Content) {
		t.Error("newest line dropped")
	}
}

func TestPrefillIsTheLastAssistantMessage(t *testing.T) {
	in := baseInput()
	in.Prefill = "He sets down the hammer and"
	out := Build(in)
	last := out.Messages[len(out.Messages)-1]
	if last.Role != llm.RoleAssistant || last.Content != in.Prefill {
		t.Errorf("last = %+v", last)
	}
}

// lastTurn is the last message that is not a system message: what a server that lifts system
// messages into the system prompt sees last.
func lastTurn(msgs []llm.Message) llm.Message {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != llm.RoleSystem {
			return msgs[i]
		}
	}
	return llm.Message{}
}

func TestEndOnUserTurnsTheTailAfterTheSpeakersOwnLine(t *testing.T) {
	in := baseInput()
	// A continuation: the history ends on Torvin's own line, the nudge follows.
	in.History = append(in.History, Line{SpeakerID: "chr_t", Name: "Torvin", Role: LineCharacter, Content: "He lifts the blade and"})
	in.Nudge = "[Continue it.]"
	kobold := Build(in).Messages
	if last := kobold[len(kobold)-1]; last.Role != llm.RoleSystem || lastTurn(kobold).Role != llm.RoleAssistant {
		t.Fatalf("KoboldCpp keeps the system tail:\n%s", joined(kobold))
	}

	in.EndOnUser = true
	msgs := Build(in).Messages
	last := msgs[len(msgs)-1]
	if last.Role != llm.RoleUser || !strings.Contains(last.Content, "[Continue it.]") {
		t.Fatalf("last = %+v\n%s", last, joined(msgs))
	}
	// Same words, same order: only the tail's role changes.
	if len(msgs) != len(kobold) || msgs[len(msgs)-2].Role != llm.RoleAssistant || last.Content != kobold[len(kobold)-1].Content {
		t.Errorf("tail moved:\n%s", joined(msgs))
	}
	if msgs[0].Role != llm.RoleSystem || msgs[0].Content != kobold[0].Content {
		t.Errorf("the preset's lead must stay the system prompt: %+v", msgs[0])
	}
}

func TestEndOnUserLeavesAPlayerEndingAlone(t *testing.T) {
	in := baseInput() // ends on Aria's line
	want := joined(Build(in).Messages)
	in.EndOnUser = true
	if got := joined(Build(in).Messages); got != want {
		t.Errorf("changed a request that already ends on the user:\n%s", got)
	}
}

func TestEndOnUserOpening(t *testing.T) {
	in := baseInput()
	in.History = nil
	in.Nudge = "[Open the story.]"
	in.EndOnUser = true
	msgs := Build(in).Messages
	if msgs[0].Role != llm.RoleSystem {
		t.Errorf("first = %+v", msgs[0])
	}
	if last := msgs[len(msgs)-1]; last.Role != llm.RoleUser || !strings.Contains(last.Content, "[Open the story.]") {
		t.Errorf("an opening with no history must still end on a user turn:\n%s", joined(msgs))
	}
}

func TestEndOnUserWithNothingToTurn(t *testing.T) {
	in := baseInput()
	in.History = append(in.History, Line{SpeakerID: "chr_t", Name: "Torvin", Role: LineCharacter, Content: "Hm."})
	after := false
	for i, p := range in.Preset.Prompts {
		if p.Identifier == preset.MarkerChatHistory {
			after = true
			continue
		}
		if after || p.Position == preset.PositionInChat {
			in.Preset.Prompts[i].Enabled = false
		}
	}
	in.EndOnUser = true
	msgs := Build(in).Messages
	if last := msgs[len(msgs)-1]; last.Role != llm.RoleUser || last.Content != continueTurn {
		t.Errorf("last = %+v\n%s", last, joined(msgs))
	}
}

func TestDisabledBlocksAreSkipped(t *testing.T) {
	in := baseInput()
	for i := range in.Preset.Prompts {
		if in.Preset.Prompts[i].Identifier == preset.MarkerDialogueExamples {
			in.Preset.Prompts[i].Enabled = false
		}
	}
	if strings.Contains(joined(Build(in).Messages), "Example dialogue") {
		t.Error("disabled block rendered")
	}
}

func TestExpandLeavesUnknownMacros(t *testing.T) {
	if got := Expand("{{ CHAR }} and {{random::a,b}} and {{mood}}", Vars{"char": "T"}); got != "T and {{random::a,b}} and {{mood}}" {
		t.Errorf("got %q", got)
	}
}

func TestCleanReply(t *testing.T) {
	others := []string{"Aria", "Sera"}
	for in, want := range map[string]string{
		"Torvin: Maybe later.":                       "Maybe later.",
		"**Torvin:** Maybe.":                         "Maybe.",
		"He grunts.\nAria: Thanks!\nTorvin: Sure.":   "He grunts.",
		"He grunts.\n\n**Sera:** No.":                "He grunts.",
		"  \n\nHe grunts. Aria: is a name mid-line.": "He grunts. Aria: is a name mid-line.",
	} {
		if got := CleanReply(in, "Torvin", others); got != want {
			t.Errorf("CleanReply(%q) = %q, want %q", in, got, want)
		}
	}
	if Cutoff("fine so far", others) != -1 {
		t.Error("false cutoff")
	}
}

func TestPickGrammarAndParse(t *testing.T) {
	in := baseInput()
	req := BuildPick(PickInput{PlayerName: "Aria", Candidates: in.Present, Recent: in.History})
	if req.Grammar != `root ::= "Torvin" | "Sera" | "Narrator"` {
		t.Errorf("grammar = %q", req.Grammar)
	}
	for answer, want := range map[string]int{
		"Sera":                   1,
		" narrator.":             2,
		"I think Torvin should.": 0,
		"Torvin, or maybe Sera":  0,
		"nobody":                 -1,
		`"Sera"`:                 1,
	} {
		if got := ParsePick(answer, req.Names); got != want {
			t.Errorf("ParsePick(%q) = %d, want %d", answer, got, want)
		}
	}
	if gbnfLiteral(`a "b" \c`) != `"a \"b\" \\c"` {
		t.Errorf("literal = %s", gbnfLiteral(`a "b" \c`))
	}
}

// The format rule rides at the very end with the reminder, where small models weight it most.
func TestFormatRuleIsLast(t *testing.T) {
	out := Build(baseInput())
	last := out.Messages[len(out.Messages)-1]
	if !strings.Contains(last.Content, "*asterisks*") || !strings.Contains(last.Content, "Reply as Torvin only") {
		t.Errorf("last message = %q", last.Content)
	}
}

func TestLocationAndStoryState(t *testing.T) {
	in := baseInput()
	in.Location = "The Forge"
	in.LocationDescription = "Hot and loud; {{char}} works here."
	in.Exits = []Exit{{Name: "Market", Minutes: 10, Took: "10 minutes"}, {Name: "Docks", Took: "1 hour"}}
	in.Now = "Day 2, 14:20 (afternoon)"
	all := joined(Build(in).Messages)
	for _, want := range []string{
		"Current location: The Forge\nHot and loud; Torvin works here.",
		"Ways on from here: Market (10 minutes), Docks (1 hour).",
		StoryStateHeader + "\nTime: Day 2, 14:20 (afternoon)\nPlace: The Forge\nHere: Aria, Torvin, Sera",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	// Without a map or clock there is no state block at all.
	if all := joined(Build(baseInput()).Messages); strings.Contains(all, StoryStateHeader) || strings.Contains(all, "Current location") {
		t.Errorf("empty state rendered:\n%s", all)
	}
}
