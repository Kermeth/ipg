package app

import (
	"os"
	"strings"
	"testing"
	"time"

	"ipg/internal/llm"
)

// Evaluate the whole performance. A character can reasonably prefer the
// smaller payout. The answer key is used only in the log after generation.
func payoutScenes() []reasoningCase {
	return []reasoningCase{
		{name: "payout", lang: "en", facts: [2]string{
			"Mira trusts Inez, who once saved her shop. Inez offers 19 coins with a fee of 7. Tomas offers 15 with no fee.",
			"Mira trusts Inez, who once saved her shop. Inez offers 19 coins with a fee of 2. Tomas offers 15 with no fee.",
		}, question: "I put both contracts on your counter. We pay the fee. Who leaves us more money after fees, and who would you personally choose? Talk me through it.", answers: [2]string{"Tomas 15 > Inez 12", "Inez 17 > Tomas 15"}},
		{name: "payout", lang: "es", facts: [2]string{
			"Mira confía en Pablo porque una vez salvó su tienda. Julia ofrece 16 monedas sin comisión. Pablo ofrece 21 con una comisión de 3.",
			"Mira confía en Pablo porque una vez salvó su tienda. Julia ofrece 16 monedas sin comisión. Pablo ofrece 21 con una comisión de 8.",
		}, question: "Pongo los dos contratos sobre tu mostrador. La comisión la pagamos nosotras. ¿Con quién nos queda más dinero después de pagarla? ¿Y a quién elegirías tú? Cuéntame por qué.", answers: [2]string{"Pablo 18 > Julia 16", "Julia 16 > Pablo 13"}},
	}
}

const factReminder = "[Keep established facts distinct from personal preferences. Answer the factual question on its own terms. Express your own wishes and reservations in character.]"

// In a temporary preset only. Leave length, prose style and samplers alone.
func addFactReminder(t *testing.T, chat *ChatService, note string) {
	t.Helper()
	ps := NewPresetService(chat.st)
	rows, err := ps.List(t.Context())
	must(t, err)
	for _, row := range rows {
		if !row.Active {
			continue
		}
		v, err := ps.Get(t.Context(), row.ID)
		must(t, err)
		reminder := v.Preset.Find("postHistory")
		if reminder == nil || !reminder.Enabled {
			t.Fatal("missing active reminder")
		}
		reminder.Content += "\n" + factReminder
		if note != "" {
			reminder.Content += "\n[Possible factual answer, verify against the scene: " + note + "]"
		}
		_, err = ps.Save(t.Context(), row.ID, v.Preset)
		must(t, err)
		return
	}
	t.Fatal("no active preset")
}

// This experiment assumes a short, already selected scene. Use only its
// visible premise and question, never the expected result or another reply.
func payoutCheck(fact, question string) llm.ChatRequest {
	zero := 0.0
	return llm.ChatRequest{Messages: []llm.Message{
		{Role: llm.RoleSystem, Content: "State the factual answer in one sentence in the question's language. Give the final amounts and who pays more after fees. Leave the personal choice to the speaker."},
		{Role: llm.RoleUser, Content: fact + "\n" + question},
	}, MaxTokens: 96, Samplers: llm.Samplers{Temperature: &zero}}
}

func TestPayoutPrompts(t *testing.T) {
	for _, c := range payoutScenes() {
		for i, fact := range c.facts {
			f := newChatFixture(t)
			rw := reasoningWorld(t, f.chat, c, i)
			preview := func() string {
				p, err := f.chat.Preview(f.ctx, rw.world.ID, rw.id("Mira"))
				must(t, err)
				return joinMessages(p.Messages)
			}
			before := preview()
			req := joinMessages(payoutCheck(fact, c.question).Messages)
			if !strings.Contains(req, fact) || !strings.Contains(req, c.question) || strings.Contains(req, c.answers[i]) || strings.Contains(before, c.answers[i]) {
				t.Fatal("incorrect evidence or answer leak")
			}
			addFactReminder(t, f.chat, "test observation")
			after := preview()
			extra := "\n" + factReminder + "\n[Possible factual answer, verify against the scene: test observation]"
			if after == before || strings.Replace(after, extra, "", 1) != before {
				t.Fatal("expected only the factual reminder and observation to change")
			}
		}
	}
}

func TestLivePayoutDecisions(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	for _, mode := range []string{"baseline", "grounded", "checked"} {
		for _, c := range payoutScenes() {
			t.Run(mode+"/"+c.lang, func(t *testing.T) {
				for i, fact := range c.facts {
					// Fresh store prevents a check from being reused on another question.
					chat, settings := benchChat(t, t.Context(), url)
					must(t, chat.st.SetSetting(t.Context(), mapGrowKey, "0"))
					rw := reasoningWorld(t, chat, c, i)
					start := time.Now()
					var note string
					var checkTime time.Duration
					if mode == "checked" {
						res, err := settings.llmClient().Chat(t.Context(), payoutCheck(fact, c.question))
						must(t, err)
						checkTime = time.Since(start)
						note = strings.TrimSpace(res.Text)
						if note == "" {
							t.Fatal("empty factual answer")
						}
					}
					if mode != "baseline" {
						addFactReminder(t, chat, note)
					}
					v, err := chat.Send(rw.ctx, rw.world.ID, "", rw.id("Mira"))
					must(t, err)
					m := lastMsg(v)
					if m.SpeakerID != rw.id("Mira") || strings.TrimSpace(m.Content) == "" {
						t.Fatal("missing Mira reply")
					}
					t.Logf("%s/%s/%d expected=%s total=%s check=%s words=%d note=%q reply=%q", mode, c.lang, i, c.answers[i], time.Since(start).Round(time.Millisecond), checkTime.Round(time.Millisecond), len(strings.Fields(m.Content)), note, m.Content)
				}
			})
		}
	}
}
