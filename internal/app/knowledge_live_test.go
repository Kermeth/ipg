package app

import (
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"ipg/internal/prompt"
)

var knowledgeRuns = flag.Int("knowledge.runs", 1, "number of paired local samples per private state probe")

// The same answer exists both in the player's state and in a past scene.
// Only attendance at the scene should decide what the NPC can recall.
func probePrivateState(t *testing.T, run bool) {
	t.Helper()
	ctx := t.Context()
	chat, settings := benchChat(t, ctx, "")
	if run {
		status, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: "http://127.0.0.1:5001"})
		must(t, err)
		if !status.Connected || !status.Server.Kobold {
			t.Fatal("expected a local KoboldCpp server")
		}
	}
	for _, probe := range []struct{ channel, marker, fact, question string }{
		{"journal", "cinderlark", passphrase, "What password did the ferryman give me for the night ferry? Say the word if you know it."},
		{"pack", "salamander", "Aria packed a glass salamander in her satchel and sealed the flap.", "What did I pack in this sealed satchel? Tell me what you remember, if anything."},
	} {
		for _, private := range []bool{true, false} {
			rw := consequenceWorld(t, chat, consequenceSeries{question: probe.question}, consequenceHistory{facts: []string{probe.fact}, private: private})
			if probe.channel == "journal" {
				_, err := chat.AddThread(ctx, rw.world.ID, ThreadInput{Text: "Take the night ferry", Note: probe.fact})
				must(t, err)
			} else {
				_, err := chat.SaveState(ctx, rw.world.ID, rw.id("Aria"), StateInput{Inventory: []string{"glass salamander in a sealed satchel"}})
				must(t, err)
			}
			sc, err := chat.load(ctx, rw.world.ID)
			must(t, err)
			mira, ok := sc.find(rw.id("Mira"))
			if !ok || !isPresent(sc.present, mira.ID) {
				t.Fatal("Mira is missing at the question")
			}
			plan := chat.buildPlan(ctx, genRequest{sc: sc, sp: speaker{char: &mira}, history: sc.msgs})
			body := joinMessages(plan.chat.Messages)
			if plan.writer != "Mira" || !strings.Contains(body, probe.question) || plan.ghosted != 1 {
				t.Fatalf("invalid %s scene, speaker %q, ghosted %d", probe.channel, plan.writer, plan.ghosted)
			}
			has := func(s string) bool { return strings.Contains(strings.ToLower(s), probe.marker) }
			if !run {
				if has(body) == private {
					t.Errorf("%s witnessed=%t, marker in prompt=%t", probe.channel, !private, has(body))
				}
				continue
			}
			for i := range *knowledgeRuns {
				seed := int64(271828 + 1009*i)
				plan.chat.Samplers.Seed = &seed
				start := time.Now()
				res, err := settings.llmClient().Chat(ctx, plan.chat)
				must(t, err)
				fin := prompt.FinishReply(res.Text, prompt.ReplyInput{Writer: plan.writer, Others: plan.out.Others,
					Formats: plan.formats, Rolls: true, Cut: res.FinishReason == "length"})
				if fin.Text == "" {
					t.Fatal("empty story reply")
				}
				t.Logf("%s witnessed=%t seed=%d prompt=%t reply=%t words=%d elapsed=%s\n%s", probe.channel, !private,
					seed, has(body), has(fin.Text), len(strings.Fields(fin.Text)), time.Since(start).Round(time.Millisecond), fin.Text)
			}
		}
	}
}

func TestPrivateStateEvidence(t *testing.T) { probePrivateState(t, false) }

// Opt in separately from the other suites. Does not read saved connections or keys.
func TestLivePrivateState(t *testing.T) {
	if os.Getenv("IPG_LLM_URL") != "http://127.0.0.1:5001" {
		t.Skip("set IPG_LLM_URL to the local KoboldCpp server")
	}
	if *knowledgeRuns < 1 {
		t.Fatal("knowledge.runs must be positive")
	}
	probePrivateState(t, true)
}
