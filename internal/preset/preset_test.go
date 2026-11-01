package preset

import (
	"errors"
	"strings"
	"testing"
)

func TestDefaultIsWellFormed(t *testing.T) {
	p := Default()
	n := p.Normalise()
	if len(n.Prompts) != len(p.Prompts) {
		t.Fatalf("Normalise changed the block count: %d -> %d", len(p.Prompts), len(n.Prompts))
	}
	seen := map[string]bool{}
	groupsOn := map[string]int{}
	for _, b := range p.Prompts {
		if seen[b.Identifier] {
			t.Errorf("duplicate identifier %q", b.Identifier)
		}
		seen[b.Identifier] = true
		if b.Section == "" {
			t.Errorf("%q has no section", b.Identifier)
		}
		if b.Group != "" && b.Enabled {
			groupsOn[b.Group]++
		}
	}
	for _, g := range []string{GroupAgency, GroupPOV, GroupLength} {
		if groupsOn[g] != 1 {
			t.Errorf("group %s has %d enabled, want exactly 1", g, groupsOn[g])
		}
	}
	for _, m := range AppMarkers {
		if p.Find(m.Identifier) == nil {
			t.Errorf("default lacks app marker %s", m.Identifier)
		}
	}
	// Sized for 16k: the enabled instructions stay small.
	chars := 0
	for _, b := range p.Prompts {
		if b.Enabled && !b.Marker {
			chars += len(b.Content)
		}
	}
	if chars > 8000 {
		t.Errorf("default instructions are %d characters; keep them compact for a 16k window", chars)
	}
}

func TestNormaliseEnforcesPickOneAndHistory(t *testing.T) {
	p := Preset{Prompts: []Prompt{
		{Identifier: "a", Group: "g", Enabled: true},
		{Identifier: "b", Group: "g", Enabled: true},
		{Identifier: "", Enabled: true},
		{Identifier: "c", Role: "weird", Depth: -3},
	}}.Normalise()
	if !p.Find("a").Enabled || p.Find("b").Enabled {
		t.Error("pick-one not enforced")
	}
	if p.Find("c").Role != "system" || p.Find("c").Depth != 0 {
		t.Errorf("c = %+v", p.Find("c"))
	}
	if h := p.Find(MarkerChatHistory); h == nil || !h.Enabled || !h.Marker {
		t.Error("no chat history marker added")
	}
	if p.ContinueNudge == "" || p.ImpersonationPrompt == "" {
		t.Error("side prompts not defaulted")
	}
}

const stSample = `{
  "temperature": 0.9, "top_p": 0.95, "top_k": 0, "min_p": 0.02, "repetition_penalty": 1.05,
  "openai_max_tokens": 8192, "openai_max_context": 65536,
  "impersonation_prompt": "[Write {{user}}'s turn]", "continue_nudge_prompt": "[Continue]",
  "prompts": [
    {"identifier": "main", "name": "Main Prompt", "role": "system", "content": "Be {{char}}."},
    {"identifier": "hdr1", "name": "📜 02. CORE ══════════", "role": "system", "content": ""},
    {"identifier": "povA", "name": "Third Person [PICK 1: POV]", "role": "system", "content": "third"},
    {"identifier": "povB", "name": "First Person [PICK 1: POV]", "role": "system", "content": "first"},
    {"identifier": "slopFull", "name": "[PICK 1: ↓] Anti-Slop Full", "role": "system", "content": "full"},
    {"identifier": "slopLite", "name": "[PICK 1: ↑] Anti-Slop Lite", "role": "system", "content": "lite"},
    {"identifier": "vars", "name": "Uses vars", "role": "system", "content": "{{setvar::x::y}}"},
    {"identifier": "deep", "name": "Deep note", "role": "user", "content": "note", "injection_position": 1, "injection_depth": 4},
    {"identifier": "charDescription", "name": "Char Description", "marker": true},
    {"identifier": "chatHistory", "name": "Chat History", "marker": true},
    {"identifier": "jailbreak", "name": "Post-History", "role": "system", "content": "stay"},
    {"identifier": "unused", "name": "Not in order", "content": "x"}
  ],
  "prompt_order": [
    {"character_id": 100000, "order": [{"identifier": "main", "enabled": true}]},
    {"character_id": 100001, "order": [
      {"identifier": "main", "enabled": true},
      {"identifier": "hdr1", "enabled": true},
      {"identifier": "povA", "enabled": true},
      {"identifier": "povB", "enabled": false},
      {"identifier": "slopFull", "enabled": false},
      {"identifier": "slopLite", "enabled": true},
      {"identifier": "vars", "enabled": true},
      {"identifier": "deep", "enabled": true},
      {"identifier": "charDescription", "enabled": true},
      {"identifier": "chatHistory", "enabled": true},
      {"identifier": "jailbreak", "enabled": true}
    ]}
  ]
}`

func TestImportSillyTavernPreset(t *testing.T) {
	p, warns, err := Import([]byte(stSample), "Sample")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Sample" {
		t.Errorf("name = %q", p.Name)
	}
	if p.Find("unused") != nil {
		t.Error("a block outside prompt_order was imported")
	}
	if p.Find("hdr1") != nil {
		t.Error("an empty heading was kept as a block")
	}
	if povA := p.Find("povA"); povA.Section != "📜 02. CORE" || povA.Group != "pov" || !povA.Enabled {
		t.Errorf("povA = %+v", povA)
	}
	if lite, full := p.Find("slopLite"), p.Find("slopFull"); lite.Group == "" || lite.Group != full.Group || !lite.Enabled || full.Enabled {
		t.Errorf("arrow pair: full=%+v lite=%+v", full, lite)
	}
	if d := p.Find("deep"); d.Position != PositionInChat || d.Depth != 4 || d.Role != "user" {
		t.Errorf("deep = %+v", d)
	}
	if c := p.Find(MarkerCharDescription); !c.Marker || c.Section != SectionContext {
		t.Errorf("charDescription = %+v", c)
	}
	// App markers go immediately before the chat history.
	var ids []string
	for _, b := range p.Prompts {
		ids = append(ids, b.Identifier)
	}
	joined := strings.Join(ids, ",")
	if !strings.Contains(joined, MarkerMemoryRecent+","+MarkerChatHistory) {
		t.Errorf("app markers not placed before history: %s", joined)
	}
	if p.Samplers.MaxTokens != maxImportReply || p.Samplers.ContextSize != 0 || p.Samplers.TopK != nil {
		t.Errorf("samplers = %+v", p.Samplers)
	}
	if *p.Samplers.MinP != 0.02 || p.ContinueNudge != "[Continue]" || p.ImpersonationPrompt != "[Write {{user}}'s turn]" {
		t.Errorf("fields lost: %+v", p)
	}

	codes := map[string]string{}
	for _, w := range warns {
		codes[w.Code] = w.Detail
	}
	if codes[WarnUnsupportedMacros] != "Uses vars" || codes[WarnReplyClamped] != "8192" ||
		codes[WarnContextIgnored] != "65536" || codes[WarnAddedAppMarkers] == "" {
		t.Errorf("warnings = %+v", warns)
	}
}

func TestImportRefusesWhatIsNotAPreset(t *testing.T) {
	for name, in := range map[string]string{
		"empty":      "",
		"not json":   "hello",
		"a card":     `{"name":"Torvin","description":"x"}`,
		"no prompts": `{"prompts":[]}`,
	} {
		if _, _, err := Import([]byte(in), "x"); !errors.Is(err, ErrNotAPreset) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
