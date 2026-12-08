package app

import (
	"strings"
	"testing"

	"ipg/internal/llm"
	"ipg/internal/preset"
)

// A continuation ends on the speaker's own line. Off KoboldCpp the request must still end on
// a user turn (Gemini behind OpenRouter refuses one ending on the model's), and a preset's
// prefill is not sent there.
func TestContinueEndsOnUserOffKobold(t *testing.T) {
	for _, kobold := range []bool{true, false} {
		for _, prefill := range []bool{false, true} {
			f := newChatFixture(t)
			if kobold {
				f.chat.settings.remember(f.chat.settings.llmClient(), llm.Info{Kobold: true}, nil)
			}
			if prefill {
				ps := NewPresetService(f.st)
				rows, err := ps.List(f.ctx)
				if err != nil || len(rows) == 0 {
					t.Fatal(rows, err)
				}
				p := preset.Default()
				p.Name = "Prefill"
				p.ContinuePrefill = true
				if _, err := ps.Save(f.ctx, rows[0].ID, p); err != nil {
					t.Fatal(err)
				}
			}
			f.model.replies = []string{"*The tide turns and*", " the boats lift."}
			if _, err := f.chat.Send(f.ctx, f.world.ID, "I watch the harbour.", ""); err != nil {
				t.Fatal(err)
			}
			if _, err := f.chat.Continue(f.ctx, f.world.ID); err != nil {
				t.Fatal(err)
			}
			raw, _ := f.model.lastRequest()["messages"].([]any)
			var roles, contents []string
			for _, m := range raw {
				mm, _ := m.(map[string]any)
				r, _ := mm["role"].(string)
				c, _ := mm["content"].(string)
				roles, contents = append(roles, r), append(contents, c)
			}
			if len(roles) < 2 {
				t.Fatalf("kobold=%v prefill=%v: %q", kobold, prefill, roles)
			}
			last, lastText := roles[len(roles)-1], contents[len(contents)-1]
			switch {
			case kobold && prefill:
				if last != llm.RoleAssistant || !strings.Contains(lastText, "The tide turns and") {
					t.Errorf("KoboldCpp prefill: last %s %q", last, lastText)
				}
			case kobold:
				if last != llm.RoleSystem || roles[len(roles)-2] != llm.RoleAssistant || !strings.Contains(lastText, "cut off") {
					t.Errorf("KoboldCpp nudge: roles %q, last %q", roles, lastText)
				}
			default:
				if last != llm.RoleUser || !strings.Contains(lastText, "cut off") {
					t.Errorf("prefill=%v elsewhere: roles %q, last %q", prefill, roles, lastText)
				}
				if roles[0] != llm.RoleSystem {
					t.Errorf("the system prompt stays first: %q", roles)
				}
			}
		}
	}
}
