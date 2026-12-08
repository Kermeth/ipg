package app

import (
	"encoding/json"
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/preset"
	"ipg/internal/store"
)

func TestPresetsSeedTheBuiltinAndTrackTheActiveOne(t *testing.T) {
	f := newChatFixture(t)
	ps := NewPresetService(f.st)

	list, err := ps.List(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Name != preset.DefaultName || !list[0].Active || list[0].Outdated {
		t.Fatalf("seeded list = %+v", list)
	}

	// Editing enforces pick-one and keeps a history marker, whatever was sent.
	v, _ := ps.Get(f.ctx, list[0].ID)
	p := v.Preset
	p.Name = "Mine"
	for i := range p.Prompts {
		if p.Prompts[i].Group == preset.GroupPOV {
			p.Prompts[i].Enabled = true
		}
	}
	saved, err := ps.Save(f.ctx, v.ID, p)
	if err != nil {
		t.Fatal(err)
	}
	on := 0
	for _, b := range saved.Preset.Prompts {
		if b.Group == preset.GroupPOV && b.Enabled {
			on++
		}
	}
	if on != 1 || saved.Name != "Mine" {
		t.Errorf("after save: %d POV blocks enabled, name %q", on, saved.Name)
	}

	if err := ps.Delete(f.ctx, v.ID); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("deleting the last preset: %v", err)
	}

	dup, err := ps.Duplicate(f.ctx, v.ID)
	if err != nil || dup.Name != "Mine (copy)" || dup.Active {
		t.Fatalf("duplicate = %+v, %v", dup.PresetSummary, err)
	}
	if err := ps.SetActive(f.ctx, dup.ID); err != nil {
		t.Fatal(err)
	}
	if got := loadActivePreset(f.ctx, f.st); got.Name != "Mine (copy)" {
		t.Errorf("active = %q", got.Name)
	}
	// Deleting the active preset falls back to another rather than to nothing.
	if err := ps.Delete(f.ctx, dup.ID); err != nil {
		t.Fatal(err)
	}
	if got := loadActivePreset(f.ctx, f.st); got.Name != "Mine" {
		t.Errorf("after deleting the active one = %q", got.Name)
	}

	reset, err := ps.ResetToBuiltin(f.ctx, v.ID)
	if err != nil || reset.Name != "Mine" || len(reset.Preset.Prompts) != len(preset.Default().Prompts) {
		t.Errorf("reset = %+v, %v", reset.PresetSummary, err)
	}
}

func TestPresetImport(t *testing.T) {
	f := newChatFixture(t)
	ps := NewPresetService(f.st)
	st := `{"temperature":0.7,"openai_max_tokens":300,"prompts":[
		{"identifier":"main","name":"Main","role":"system","content":"Be {{char}}."},
		{"identifier":"chatHistory","name":"Chat History","marker":true}],
		"prompt_order":[{"character_id":100001,"order":[{"identifier":"main","enabled":true},{"identifier":"chatHistory","enabled":true}]}]}`
	res, err := ps.Import(f.ctx, st, "My Preset.json")
	if err != nil {
		t.Fatal(err)
	}
	if res.View.Name != "My Preset" || res.View.Preset.Find(preset.MarkerPresentCast) == nil {
		t.Errorf("import = %+v", res.View.PresetSummary)
	}
	if _, err := ps.Import(f.ctx, `{"name":"a card"}`, "x.json"); apperr.CodeOf(err) != apperr.CodeNotAPreset {
		t.Errorf("not a preset: %v", err)
	}
}

func TestTheActivePresetDrivesGeneration(t *testing.T) {
	f := newChatFixture(t)
	ps := NewPresetService(f.st)
	list, _ := ps.List(f.ctx)
	v, _ := ps.Get(f.ctx, list[0].ID)
	v.Preset.Find("main").Content = "CUSTOM MAIN for {{char}}."
	v.Preset.Samplers.MaxTokens = 123
	if _, err := ps.Save(f.ctx, v.ID, v.Preset); err != nil {
		t.Fatal(err)
	}
	f.model.replies = []string{"Fine."}
	f.chat.Send(f.ctx, f.world.ID, "Hi", NarratorID)
	req := f.model.lastRequest()
	msgs, _ := json.Marshal(req["messages"])
	if !strings.Contains(string(msgs), "CUSTOM MAIN for Narrator.") || req["max_tokens"] != 123.0 {
		t.Errorf("request did not follow the preset: max_tokens=%v %s", req["max_tokens"], msgs)
	}
}

func TestThinkingIsKeptOutOfTheReply(t *testing.T) {
	f := newChatFixture(t)
	f.model.replies = []string{"<think>The farmer should be wary.</think>*He squints.* \"Who are you?\""}
	v, err := f.chat.Send(f.ctx, f.world.ID, "Hello", NarratorID)
	if err != nil {
		t.Fatal(err)
	}
	m := v.Messages[1]
	if m.Content != `*He squints.* "Who are you?"` || m.Reasoning != "The farmer should be wary." {
		t.Errorf("message = %q / reasoning %q", m.Content, m.Reasoning)
	}
	var thought, shown string
	for _, e := range f.events {
		if cs, ok := e.(ChatStream); ok {
			if cs.Reasoning {
				thought += cs.Chunk
			} else {
				shown += cs.Chunk
			}
		}
	}
	if strings.Contains(shown, "wary") || !strings.Contains(thought, "wary") {
		t.Errorf("stream leaked thinking: shown=%q thought=%q", shown, thought)
	}
	// The next prompt must not carry the reasoning either.
	f.model.replies = []string{"Next."}
	f.chat.Send(f.ctx, f.world.ID, "I'm a traveller.", NarratorID)
	msgs, _ := json.Marshal(f.model.lastRequest()["messages"])
	if strings.Contains(string(msgs), "wary") {
		t.Errorf("reasoning reached a later prompt: %s", msgs)
	}
}

func TestImpersonateFillsTheComposerOnly(t *testing.T) {
	f := newChatFixture(t)
	f.model.replies = []string{"The tide rises.", "You: *I step back.* \"Not today.\"\nNarrator: The wave hits."}
	f.chat.Send(f.ctx, f.world.ID, "I wade in.", NarratorID)
	text, err := f.chat.Impersonate(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if text != `*I step back.* "Not today."` {
		t.Errorf("impersonation = %q", text)
	}
	v, _ := f.chat.View(f.ctx, f.world.ID)
	if len(v.Messages) != 2 {
		t.Errorf("impersonation was stored: %+v", v.Messages)
	}
	msgs, _ := json.Marshal(f.model.lastRequest()["messages"])
	if !strings.Contains(string(msgs), "next turn only") {
		t.Errorf("impersonation prompt missing: %s", msgs)
	}
}

func TestContinueUsesTheNudgeByDefault(t *testing.T) {
	f := newChatFixture(t)
	f.model.replies = []string{"She opens the door and", "steps through."}
	f.chat.Send(f.ctx, f.world.ID, "Go on.", NarratorID)
	v, err := f.chat.Continue(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Messages[1].Content; got != "*She opens the door and steps through.*" {
		t.Errorf("continued = %q", got)
	}
	var msgs []map[string]any
	raw, _ := json.Marshal(f.model.lastRequest()["messages"])
	_ = json.Unmarshal(raw, &msgs)
	// The fixture's server is not KoboldCpp, so the nudge ends the request as a user turn
	// (TestContinueEndsOnUserOffKobold has both shapes).
	last := msgs[len(msgs)-1]
	if last["role"] != "user" || !strings.Contains(last["content"].(string), "Continue it from exactly where it stopped") {
		t.Errorf("last message = %v", last)
	}
	if !strings.Contains(string(raw), "She opens the door and") {
		t.Error("the partial reply is not in the history")
	}
}

func TestPreviewMatchesWhatWouldBeSent(t *testing.T) {
	f := newChatFixture(t)
	torvin, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Torvin", Description: "A smith."})
	f.chat.SetPresent(f.ctx, f.world.ID, torvin.ID, true)
	p, err := f.chat.Preview(f.ctx, f.world.ID, torvin.ID)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := json.Marshal(p.Messages)
	if p.SpeakerName != "Torvin" || !strings.Contains(string(all), "You are Torvin") || p.Tokens <= 0 || len(p.Blocks) == 0 {
		t.Errorf("preview = %+v", p)
	}
	if p.ContextSize != preset.DefaultContext || p.MaxTokens != 700 {
		t.Errorf("sizes = %d / %d", p.ContextSize, p.MaxTokens)
	}
	if len(f.model.requests) != 0 {
		t.Error("preview called the model")
	}
}
